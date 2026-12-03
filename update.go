package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const (
	releaseRepo     = "Gerrproger/termius-backup"
	releaseAPI      = "https://api.github.com/repos/" + releaseRepo + "/releases/latest"
	checksumFile    = "checksums.txt"
	maxManifestSize = 1 << 20
	maxBinarySize   = 128 << 20
)

type githubRelease struct {
	TagName string        `json:"tag_name"`
	Assets  []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type updateAssets struct {
	tag       string
	version   string
	binary    githubAsset
	checksums githubAsset
}

func selfUpdate() {
	fmt.Println("Checking for updates...")

	assets, err := findUpdate(releaseClient(), runtime.GOOS, runtime.GOARCH, version)
	if err != nil {
		fatalf("%v", err)
	}
	if assets.version == version {
		fmt.Printf("Already up to date (v%s)\n", version)
		return
	}

	fmt.Printf("Updating v%s -> v%s ...\n", version, assets.version)
	payload, err := downloadVerifiedBinary(releaseClient(), assets)
	if err != nil {
		fatalf("%v", err)
	}
	if err := replaceRunningBinary(payload); err != nil {
		fatalf("cannot replace binary (try with sudo): %v", err)
	}
	fmt.Printf("Updated to v%s\n", assets.version)
}

func releaseClient() *http.Client {
	return &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("too many redirects")
			}
			return validateReleaseAPIURL(req.URL)
		},
	}
}

func releaseAssetClient(base *http.Client, tag, name string) *http.Client {
	client := *base
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("too many redirects")
		}
		return validateReleaseRedirect(req.URL, tag, name)
	}
	return &client
}

func findUpdate(client *http.Client, goos, goarch, currentVersion string) (updateAssets, error) {
	resp, err := client.Get(releaseAPI)
	if err != nil {
		return updateAssets{}, fmt.Errorf("cannot check for updates: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return updateAssets{}, fmt.Errorf("cannot check for updates: server returned %s", resp.Status)
	}

	var release githubRelease
	decoder := json.NewDecoder(io.LimitReader(resp.Body, maxManifestSize))
	if err := decoder.Decode(&release); err != nil {
		return updateAssets{}, fmt.Errorf("cannot parse release info: %w", err)
	}
	return selectUpdateAssets(release, goos, goarch, currentVersion)
}

func selectUpdateAssets(release githubRelease, goos, goarch, currentVersion string) (updateAssets, error) {
	latest, err := parseReleaseVersion(release.TagName)
	if err != nil {
		return updateAssets{}, err
	}
	current, err := parseVersion(currentVersion)
	if err != nil {
		return updateAssets{}, fmt.Errorf("invalid current version %q: %w", currentVersion, err)
	}
	cmp := compareVersions(latest, current)
	if cmp < 0 {
		return updateAssets{}, fmt.Errorf("refusing version downgrade from %s to %s", currentVersion, release.TagName)
	}
	if cmp == 0 {
		return updateAssets{tag: release.TagName, version: currentVersion}, nil
	}
	if goos != "darwin" && goos != "linux" && goos != "windows" {
		return updateAssets{}, fmt.Errorf("unsupported operating system %q", goos)
	}
	if goarch != "amd64" && goarch != "arm64" {
		return updateAssets{}, fmt.Errorf("unsupported architecture %q", goarch)
	}
	binaryName := fmt.Sprintf("tb-%s-%s", goos, goarch)
	if goos == "windows" {
		binaryName += ".exe"
	}
	assets := make(map[string]githubAsset, len(release.Assets))
	for _, asset := range release.Assets {
		if _, exists := assets[asset.Name]; exists {
			return updateAssets{}, fmt.Errorf("duplicate release asset %q", asset.Name)
		}
		assets[asset.Name] = asset
	}

	result := updateAssets{
		tag:     release.TagName,
		version: strings.TrimPrefix(release.TagName, "v"),
	}
	var ok bool
	if result.binary, ok = assets[binaryName]; !ok {
		return updateAssets{}, fmt.Errorf("no binary found for %s/%s in release %s", goos, goarch, release.TagName)
	}
	if result.checksums, ok = assets[checksumFile]; !ok {
		return updateAssets{}, fmt.Errorf("release %s is missing %s", release.TagName, checksumFile)
	}
	if err := validateReleaseAssetURL(result.binary.BrowserDownloadURL, release.TagName, binaryName); err != nil {
		return updateAssets{}, err
	}
	if err := validateReleaseAssetURL(result.checksums.BrowserDownloadURL, release.TagName, checksumFile); err != nil {
		return updateAssets{}, err
	}
	return result, nil
}

func parseReleaseVersion(tag string) ([3]int, error) {
	if !strings.HasPrefix(tag, "v") {
		return [3]int{}, fmt.Errorf("invalid release tag %q", tag)
	}
	parsed, err := parseVersion(strings.TrimPrefix(tag, "v"))
	if err != nil {
		return [3]int{}, fmt.Errorf("invalid release tag %q: %w", tag, err)
	}
	return parsed, nil
}

func parseVersion(value string) ([3]int, error) {
	parts := strings.Split(value, ".")
	var result [3]int
	if len(parts) != len(result) {
		return result, fmt.Errorf("expected major.minor.patch")
	}
	for i, part := range parts {
		if part == "" || (len(part) > 1 && part[0] == '0') {
			return result, fmt.Errorf("invalid numeric component %q", part)
		}
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 {
			return result, fmt.Errorf("invalid numeric component %q", part)
		}
		result[i] = number
	}
	return result, nil
}

func compareVersions(left, right [3]int) int {
	for i := range left {
		if left[i] < right[i] {
			return -1
		}
		if left[i] > right[i] {
			return 1
		}
	}
	return 0
}

func downloadVerifiedBinary(client *http.Client, assets updateAssets) ([]byte, error) {
	manifest, err := downloadLimited(releaseAssetClient(client, assets.tag, checksumFile), assets.checksums.BrowserDownloadURL, maxManifestSize)
	if err != nil {
		return nil, fmt.Errorf("cannot download %s: %w", checksumFile, err)
	}
	expected, err := checksumForAsset(manifest, assets.binary.Name)
	if err != nil {
		return nil, err
	}
	payload, err := downloadLimited(releaseAssetClient(client, assets.tag, assets.binary.Name), assets.binary.BrowserDownloadURL, maxBinarySize)
	if err != nil {
		return nil, fmt.Errorf("cannot download update: %w", err)
	}
	actual := sha256.Sum256(payload)
	if actual != expected {
		return nil, fmt.Errorf("update checksum mismatch for %s", assets.binary.Name)
	}
	return payload, nil
}

func checksumForAsset(manifest []byte, assetName string) ([sha256.Size]byte, error) {
	var expected [sha256.Size]byte
	entries := make(map[string][sha256.Size]byte)
	scanner := bufio.NewScanner(strings.NewReader(string(manifest)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return expected, fmt.Errorf("invalid %s entry %q", checksumFile, line)
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name == "" || filepath.Base(name) != name {
			return expected, fmt.Errorf("invalid filename in %s", checksumFile)
		}
		sum, err := hex.DecodeString(fields[0])
		if err != nil || len(sum) != sha256.Size {
			return expected, fmt.Errorf("invalid SHA-256 digest in %s", checksumFile)
		}
		if _, exists := entries[name]; exists {
			return expected, fmt.Errorf("duplicate checksum for %q", name)
		}
		var digest [sha256.Size]byte
		copy(digest[:], sum)
		entries[name] = digest
	}
	if err := scanner.Err(); err != nil {
		return expected, fmt.Errorf("cannot read %s: %w", checksumFile, err)
	}
	expected, ok := entries[assetName]
	if !ok {
		return expected, fmt.Errorf("%s does not contain %q", checksumFile, assetName)
	}
	return expected, nil
}

func downloadLimited(client *http.Client, rawURL string, limit int64) ([]byte, error) {
	resp, err := client.Get(rawURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("server returned %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("download exceeds %d bytes", limit)
	}
	return data, nil
}

func validateReleaseAssetURL(rawURL, tag, asset string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid download URL: %w", err)
	}
	if err := validateHTTPSURL(u); err != nil {
		return err
	}
	expected := "/" + releaseRepo + "/releases/download/" + tag + "/" + asset
	if !strings.EqualFold(u.Hostname(), "github.com") || u.Port() != "" ||
		u.Path != expected || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("unsafe download URL for %s", asset)
	}
	return nil
}

func validateReleaseAPIURL(u *url.URL) error {
	if err := validateHTTPSURL(u); err != nil {
		return err
	}
	expected := "/repos/" + releaseRepo + "/releases/latest"
	if strings.EqualFold(u.Hostname(), "api.github.com") &&
		u.Port() == "" && u.Path == expected && u.RawQuery == "" && u.Fragment == "" {
		return nil
	}
	return fmt.Errorf("unsafe update API redirect to %q", u.Hostname())
}

func validateReleaseRedirect(u *url.URL, tag, asset string) error {
	if err := validateHTTPSURL(u); err != nil {
		return err
	}
	expected := "/" + releaseRepo + "/releases/download/" + tag + "/" + asset
	switch strings.ToLower(u.Hostname()) {
	case "github.com":
		if u.Port() == "" && u.Path == expected && u.RawQuery == "" && u.Fragment == "" {
			return nil
		}
	case "release-assets.githubusercontent.com", "objects.githubusercontent.com":
		if u.Port() == "" {
			return nil
		}
	}
	return fmt.Errorf("unsafe update redirect to %q", u.Hostname())
}

func validateHTTPSURL(u *url.URL) error {
	if u == nil || !strings.EqualFold(u.Scheme, "https") || u.User != nil || u.Host == "" {
		return fmt.Errorf("release URL must use HTTPS without credentials")
	}
	return nil
}

func replaceRunningBinary(payload []byte) error {
	exePath, err := os.Executable()
	if err != nil {
		return err
	}
	exePath, err = filepath.EvalSymlinks(exePath)
	if err != nil {
		return err
	}

	temp, err := os.CreateTemp(filepath.Dir(exePath), ".tb-update-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)

	if _, err := temp.Write(payload); err == nil {
		err = temp.Chmod(0755)
	}
	if err == nil {
		err = temp.Sync()
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(tempName, exePath); err == nil {
		return nil
	}

	oldPath := exePath + ".old"
	_ = os.Remove(oldPath)
	if err := os.Rename(exePath, oldPath); err != nil {
		return err
	}
	if err := os.Rename(tempName, exePath); err != nil {
		_ = os.Rename(oldPath, exePath)
		return err
	}
	_ = os.Remove(oldPath)
	return nil
}
