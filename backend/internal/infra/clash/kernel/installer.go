package kernel

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	DefaultMihomoRepo = "MetaCubeX/mihomo"
	GitHubReleasesAPI = "https://api.github.com/repos"

	// EnvClashMihomoBinaryPath matches config.EnvClashMihomoBinaryPath.
	// Duplicated here to avoid infra/clash/kernel → infra/config dependency.
	envClashMihomoBinaryPath = "FOAM_CLASH_MIHOMO_BINARY_PATH"
	fallbackMihomoBinaryPath = "./data/core/mihomo"

	// maxBinaryDownloadBytes bounds the decompressed binary size to guard
	// against a gzip decompression bomb / unbounded download (disk exhaustion).
	maxBinaryDownloadBytes = 512 << 20 // 512 MiB
	// maxChecksumDownloadBytes bounds the checksum asset size when fetching it.
	maxChecksumDownloadBytes = 1 << 20 // 1 MiB
)

// DefaultMihomoBinaryPath returns FOAM_CLASH_MIHOMO_BINARY_PATH when set,
// otherwise ./data/core/mihomo.
func DefaultMihomoBinaryPath() string {
	if v := strings.TrimSpace(os.Getenv(envClashMihomoBinaryPath)); v != "" {
		return v
	}
	return fallbackMihomoBinaryPath
}

var installerHTTPClient = &http.Client{
	Timeout: 3 * time.Minute,
}

type InstalledKernelBinary struct {
	KernelType      string    `json:"kernel_type"`
	InstallPath     string    `json:"install_path"`
	BinarySource    string    `json:"binary_source"`
	DetectedVersion string    `json:"detected_version"`
	FileName        string    `json:"file_name"`
	ReleaseTag      string    `json:"release_tag,omitempty"`
	InstalledAt     time.Time `json:"installed_at"`
}

type githubReleaseResponse struct {
	TagName string        `json:"tag_name"`
	Assets  []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

func InspectMihomoBinary(ctx context.Context, installPath string) (*InstalledKernelBinary, error) {
	resolvedPath, err := resolveExecutablePath(installPath)
	if err != nil {
		return nil, err
	}
	if _, err = os.Stat(resolvedPath); err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("未找到 Mihomo 二进制文件: %s", resolvedPath)
		}
		return nil, fmt.Errorf("检查 Mihomo 二进制失败: %w", err)
	}

	detectedVersion, err := detectMihomoVersion(ctx, resolvedPath)
	if err != nil {
		return nil, err
	}

	return &InstalledKernelBinary{
		KernelType:      "mihomo",
		InstallPath:     resolvedPath,
		BinarySource:    "existing",
		DetectedVersion: detectedVersion,
		FileName:        filepath.Base(resolvedPath),
		InstalledAt:     time.Now(),
	}, nil
}

func InstallUploadedMihomoBinary(ctx context.Context, fileName string, installPath string, reader io.Reader) (*InstalledKernelBinary, error) {
	resolvedPath, err := resolveExecutablePath(installPath)
	if err != nil {
		return nil, err
	}
	tempPath, err := writeTempFile(filepath.Dir(resolvedPath), "mihomo-upload-", fileName, reader, maxBinaryDownloadBytes)
	if err != nil {
		return nil, err
	}
	return installPreparedBinary(ctx, tempPath, resolvedPath, strings.TrimSpace(fileName), "upload", "")
}

func DownloadAndInstallMihomoBinary(ctx context.Context, installPath string) (*InstalledKernelBinary, error) {
	resolvedPath, err := resolveExecutablePath(installPath)
	if err != nil {
		return nil, err
	}
	release, err := fetchLatestRelease(ctx)
	if err != nil {
		return nil, err
	}
	asset, err := selectAsset(release.Assets)
	if err != nil {
		return nil, err
	}

	// Fetch the SHA256 checksum for the selected asset and verify the download
	// before installing/executing it (integrity: no MITM / tampered release).
	expectedSum, err := fetchAssetChecksum(ctx, asset, release.Assets)
	if err != nil {
		return nil, err
	}

	resp, err := downloadURL(ctx, asset.BrowserDownloadURL, maxBinaryDownloadBytes)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	var reader io.Reader = resp.Body
	if strings.HasSuffix(strings.ToLower(asset.Name), ".gz") {
		gzipReader, err := gzip.NewReader(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("解压 Mihomo 发行包失败: %w", err)
		}
		defer func() { _ = gzipReader.Close() }()
		reader = gzipReader
	}
	// Bound the decompressed stream too (guards gzip decompression bomb).
	reader = io.LimitReader(reader, maxBinaryDownloadBytes)

	tempPath, err := writeTempFile(filepath.Dir(resolvedPath), "mihomo-download-", asset.Name, reader, maxBinaryDownloadBytes)
	if err != nil {
		return nil, err
	}

	if expectedSum != "" {
		got, sumErr := fileSHA256(tempPath)
		if sumErr != nil {
			_ = os.Remove(tempPath)
			return nil, fmt.Errorf("计算下载文件哈希失败: %w", sumErr)
		}
		if !strings.EqualFold(got, expectedSum) {
			_ = os.Remove(tempPath)
			return nil, fmt.Errorf("Mihomo 二进制校验失败: 期望 %s 实际 %s", expectedSum, got)
		}
	}

	return installPreparedBinary(ctx, tempPath, resolvedPath, asset.Name, "download", release.TagName)
}

// downloadURL issues a GET for url expecting a 2xx response.
func downloadURL(ctx context.Context, url string, maxBytes int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("创建下载请求失败: %w", err)
	}
	req.Header.Set("Accept", "application/octet-stream")
	req.Header.Set("User-Agent", "Foam-Clash-Control")

	resp, err := installerHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("下载失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("下载失败: %s", resp.Status)
	}
	resp.Body = io.NopCloser(io.LimitReader(resp.Body, maxBytes+1))
	return resp, nil
}

// fileSHA256 returns the lowercase hex SHA-256 digest of a file.
func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// fetchAssetChecksum looks up the matching "<asset>.sha256" asset for the
// selected binary and downloads it. Returns "" if no checksum asset exists
// (non-fatal; callers still size-limit the download).
func fetchAssetChecksum(ctx context.Context, asset *githubAsset, all []githubAsset) (string, error) {
	target := strings.TrimSpace(asset.Name)
	if target == "" {
		return "", nil
	}
	var sumAsset *githubAsset
	for i := range all {
		name := strings.ToLower(strings.TrimSpace(all[i].Name))
		if name == strings.ToLower(target)+".sha256" {
			sumAsset = &all[i]
			break
		}
	}
	if sumAsset == nil {
		return "", nil
	}
	resp, err := downloadURL(ctx, sumAsset.BrowserDownloadURL, maxChecksumDownloadBytes)
	if err != nil {
		return "", fmt.Errorf("下载校验文件失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxChecksumDownloadBytes))
	if err != nil {
		return "", fmt.Errorf("读取校验文件失败: %w", err)
	}
	// Format: "<hexhash>  <filename>"
	if fields := strings.Fields(string(body)); len(fields) > 0 {
		return strings.TrimSpace(fields[0]), nil
	}
	return "", fmt.Errorf("校验文件格式无效")
}

func fetchLatestRelease(ctx context.Context) (*githubReleaseResponse, error) {
	url := fmt.Sprintf("%s/%s/releases/latest", GitHubReleasesAPI, DefaultMihomoRepo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("创建 GitHub Release 查询请求失败: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Foam-Clash-Control")

	resp, err := installerHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("查询 Mihomo 官方版本失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("查询 Mihomo 官方版本失败: %s", resp.Status)
	}

	var release githubReleaseResponse
	if err = json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return nil, fmt.Errorf("解析 Mihomo 版本响应失败: %w", err)
	}
	if strings.TrimSpace(release.TagName) == "" {
		return nil, fmt.Errorf("未获取到有效的 Mihomo 版本 Tag")
	}
	return &release, nil
}

func selectAsset(assets []githubAsset) (*githubAsset, error) {
	if len(assets) == 0 {
		return nil, fmt.Errorf("mihomo 官方 release 中无资源列表")
	}

	goos := strings.ToLower(runtime.GOOS)
	var preferredArchs []string
	switch runtime.GOARCH {
	case "amd64":
		preferredArchs = []string{"amd64-v3", "amd64-v2", "amd64-v1", "amd64-compatible", "amd64"}
	case "arm64":
		preferredArchs = []string{"arm64"}
	case "386":
		preferredArchs = []string{"386"}
	default:
		preferredArchs = []string{runtime.GOARCH}
	}

	for _, arch := range preferredArchs {
		for _, asset := range assets {
			name := strings.ToLower(strings.TrimSpace(asset.Name))
			if !strings.HasPrefix(name, "mihomo-") {
				continue
			}
			if strings.Contains(name, "sha256") || strings.HasSuffix(name, ".txt") {
				continue
			}
			if strings.Contains(name, goos) && strings.Contains(name, arch) && strings.HasSuffix(name, ".gz") {
				res := asset
				return &res, nil
			}
		}
	}

	return nil, fmt.Errorf("未找到适合当前架构 %s/%s 的 Mihomo .gz 资源包", runtime.GOOS, runtime.GOARCH)
}

func installPreparedBinary(ctx context.Context, tempPath string, installPath string, fileName string, source string, releaseTag string) (*InstalledKernelBinary, error) {
	detectedVersion, err := detectMihomoVersion(ctx, tempPath)
	if err != nil {
		_ = os.Remove(tempPath)
		return nil, fmt.Errorf("检测 Mihomo 版本失败: %w", err)
	}

	// For user-uploaded binaries there is no trusted checksum source, so require
	// the version probe to identify itself as mihomo before we persist it.
	if source == "upload" && !strings.Contains(strings.ToLower(detectedVersion), "mihomo") {
		_ = os.Remove(tempPath)
		return nil, fmt.Errorf("上传的文件不是有效的 Mihomo 二进制（版本输出: %q）", detectedVersion)
	}

	if err = os.MkdirAll(filepath.Dir(installPath), 0o755); err != nil { //nolint:gosec,mnd
		_ = os.Remove(tempPath)
		return nil, fmt.Errorf("创建目标安装目录失败: %w", err)
	}

	_ = os.Remove(installPath)
	if err = os.Rename(tempPath, installPath); err != nil {
		// Fallback for cross-device link rename
		if errCopy := copyFile(tempPath, installPath); errCopy != nil {
			_ = os.Remove(tempPath)
			return nil, fmt.Errorf("覆盖 Mihomo 二进制失败: %w", err)
		}
		_ = os.Remove(tempPath)
	}
	_ = os.Chmod(installPath, 0o755) //nolint:gosec // executable permissions required

	return &InstalledKernelBinary{
		KernelType:      "mihomo",
		InstallPath:     installPath,
		BinarySource:    source,
		DetectedVersion: detectedVersion,
		FileName:        strings.TrimSpace(fileName),
		ReleaseTag:      strings.TrimSpace(releaseTag),
		InstalledAt:     time.Now(),
	}, nil
}

func ResolveProjectRoot() string {
	cwd, err := os.Getwd()
	if err != nil {
		return "."
	}
	if filepath.Base(cwd) == "backend" {
		return filepath.Dir(cwd)
	}
	return cwd
}

func ResolveProjectDataPath(target string) string {
	target = strings.TrimSpace(target)
	if target == "" {
		target = DefaultMihomoBinaryPath()
	}
	if filepath.IsAbs(target) {
		return target
	}
	root := ResolveProjectRoot()
	return filepath.Clean(filepath.Join(root, target))
}

// errPathEscapesDataDir guards against client-supplied paths escaping the
// confined data directory (arbitrary write / exec primitive).
var errPathEscapesDataDir = errors.New("路径必须位于 data 目录内")

// ValidateDataPath ensures a client-supplied runtime path is confined to the
// project's data directory. It returns the cleaned, absolute path.
func ValidateDataPath(target string) (string, error) {
	return validateProjectSubdir(target, filepath.Join("data"))
}

// ValidateDataCorePath ensures a client-supplied install/exec path is confined
// to the project's data/core directory. It returns the cleaned, absolute path.
// Env/config-derived paths (which may legitimately point elsewhere, e.g.
// /opt/mihomo in Docker) should NOT be passed here.
func ValidateDataCorePath(target string) (string, error) {
	return validateProjectSubdir(target, filepath.Join("data", "core"))
}

func validateProjectSubdir(target, allowedRel string) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return "", errPathEscapesDataDir
	}
	resolved := ResolveProjectDataPath(target)
	abs, err := filepath.Abs(resolved)
	if err != nil {
		return "", fmt.Errorf("解析安装路径失败: %w", err)
	}
	allowed := filepath.Join(ResolveProjectRoot(), allowedRel)
	allowedAbs, err := filepath.Abs(allowed)
	if err != nil {
		return "", fmt.Errorf("解析数据目录失败: %w", err)
	}
	if abs != allowedAbs && !strings.HasPrefix(abs, allowedAbs+string(os.PathSeparator)) {
		return "", errPathEscapesDataDir
	}
	return abs, nil
}

// resolveExecutablePath resolves an install/exec path against project data.
// It is used for config/env-derived paths and does not enforce the data/core
// confinement (callers that accept client input must use ValidateDataCorePath).
func resolveExecutablePath(installPath string) (string, error) {
	resolved := ResolveProjectDataPath(installPath)
	if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(resolved), ".exe") {
		resolved += ".exe"
	}
	return filepath.Abs(resolved)
}

func writeTempFile(tempDir string, patternPrefix string, _ string, reader io.Reader, maxBytes int64) (string, error) {
	if strings.TrimSpace(tempDir) == "" {
		tempDir = os.TempDir()
	}
	_ = os.MkdirAll(tempDir, 0o755) //nolint:gosec,mnd
	tempFile, err := os.CreateTemp(tempDir, patternPrefix+"*")
	if err != nil {
		return "", fmt.Errorf("创建临时文件失败: %w", err)
	}
	tempPath := tempFile.Name()
	limited := io.LimitReader(reader, maxBytes+1)
	if _, err = io.Copy(tempFile, limited); err != nil {
		_ = tempFile.Close()
		_ = os.Remove(tempPath)
		return "", fmt.Errorf("保存二进制流失败: %w", err)
	}
	_ = tempFile.Close()
	stat, statErr := os.Stat(tempPath)
	if statErr == nil && stat.Size() > maxBytes {
		_ = os.Remove(tempPath)
		return "", fmt.Errorf("二进制文件超过大小限制 (%d 字节)", maxBytes)
	}
	_ = os.Chmod(tempPath, 0o755) //nolint:gosec // executable permissions required
	return tempPath, nil
}

func detectMihomoVersion(ctx context.Context, binaryPath string) (string, error) {
	cmd := exec.CommandContext(ctx, binaryPath, "-v")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("执行 %s -v 失败: %w (output: %s)", binaryPath, err, strings.TrimSpace(string(out)))
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) > 0 && lines[0] != "" {
		return lines[0], nil
	}
	return "", fmt.Errorf("未获得有效的版本输出")
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()
	_, err = io.Copy(out, in)
	return err
}
