package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

type testArchiveEntry struct {
	name     string
	data     []byte
	typeflag byte
	linkname string
}

func makeArchive(t *testing.T, entries ...testArchiveEntry) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	tw := tar.NewWriter(gz)
	meta, err := json.Marshal(BackupMetadata{Version: version})
	if err != nil {
		t.Fatal(err)
	}
	allEntries := append([]testArchiveEntry{{name: "metadata.json", data: meta}}, entries...)
	for _, entry := range allEntries {
		typeflag := entry.typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		header := &tar.Header{
			Name:     entry.name,
			Mode:     0600,
			Size:     int64(len(entry.data)),
			Typeflag: typeflag,
			Linkname: entry.linkname,
		}
		if typeflag != tar.TypeReg && typeflag != tar.TypeRegA {
			header.Size = 0
		}
		if err := tw.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if header.Size > 0 {
			if _, err := tw.Write(entry.data); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestReadValidatedBackupRejectsUnsafePaths(t *testing.T) {
	unsafePaths := []string{
		"../outside",
		"a/../../outside",
		"/tmp/outside",
		`C:\tmp\outside`,
		`\\server\share\outside`,
		`Local Storage/leveldb\..\..\outside`,
		"Local Storage/leveldb//CURRENT",
	}
	for _, name := range unsafePaths {
		t.Run(strings.ReplaceAll(name, "/", "_"), func(t *testing.T) {
			archive := makeArchive(t,
				testArchiveEntry{name: "window-state.json", data: []byte("valid")},
				testArchiveEntry{name: name, data: []byte("bad")},
			)
			if _, err := readValidatedBackup(bytes.NewReader(archive)); err == nil {
				t.Fatalf("accepted unsafe path %q", name)
			}
		})
	}
}

func TestReadValidatedBackupRejectsDuplicatesAndNonRegularEntries(t *testing.T) {
	duplicates := makeArchive(t,
		testArchiveEntry{name: `Local Storage\leveldb\CURRENT`, data: []byte("one")},
		testArchiveEntry{name: "Local Storage/leveldb/CURRENT", data: []byte("two")},
	)
	if _, err := readValidatedBackup(bytes.NewReader(duplicates)); err == nil {
		t.Fatal("accepted duplicate canonical paths")
	}

	for _, typeflag := range []byte{tar.TypeSymlink, tar.TypeLink, tar.TypeDir, tar.TypeChar} {
		t.Run(fmt.Sprintf("type-%d", typeflag), func(t *testing.T) {
			archive := makeArchive(t, testArchiveEntry{
				name:     "window-state.json",
				typeflag: typeflag,
				linkname: "../outside",
			})
			if _, err := readValidatedBackup(bytes.NewReader(archive)); err == nil {
				t.Fatalf("accepted tar type %d", typeflag)
			}
		})
	}
}

func TestRestoreRejectsSymlinkEscapeWithoutWriting(t *testing.T) {
	dataDir := t.TempDir()
	outside := t.TempDir()
	sentinel := filepath.Join(outside, "sentinel")
	if err := os.WriteFile(sentinel, []byte("safe"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dataDir, "Local Storage")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}

	archive := makeArchive(t, testArchiveEntry{
		name: "Local Storage/leveldb/CURRENT",
		data: []byte("malicious"),
	})
	backup, err := readValidatedBackup(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	if err := validateRestoreDestinations(dataDir, backup.files); err == nil {
		t.Fatal("accepted symlink destination component")
	}
	contents, err := os.ReadFile(sentinel)
	if err != nil {
		t.Fatal(err)
	}
	if string(contents) != "safe" {
		t.Fatal("symlink escape changed outside file")
	}
}

func TestLegacyWindowsArchivePathIsRestoredSafely(t *testing.T) {
	archive := makeArchive(t, testArchiveEntry{
		name: `Local Storage\leveldb\CURRENT`,
		data: []byte("current"),
	})
	backup, err := readValidatedBackup(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	if err := validateRestoreDestinations(dataDir, backup.files); err != nil {
		t.Fatal(err)
	}
	count, err := extractValidatedBackup(dataDir, backup.files)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("restored %d files, want 1", count)
	}
	data, err := os.ReadFile(filepath.Join(dataDir, "Local Storage", "leveldb", "CURRENT"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "current" {
		t.Fatalf("restored %q, want current", data)
	}
}

func TestSelectUpdateAssetsRejectsWrongSourceAndVersion(t *testing.T) {
	asset := func(name string) githubAsset {
		return githubAsset{
			Name:               name,
			BrowserDownloadURL: "https://github.com/Gerrproger/termius-backup/releases/download/v1.1.0/" + name,
		}
	}
	valid := githubRelease{
		TagName: "v1.1.0",
		Assets:  []githubAsset{asset("tb-linux-amd64"), asset(checksumFile)},
	}
	if _, err := selectUpdateAssets(valid, "linux", "amd64", "1.0.0"); err != nil {
		t.Fatal(err)
	}

	windowsArm64 := githubRelease{
		TagName: "v1.1.0",
		Assets: []githubAsset{
			asset("tb-windows-arm64.exe"),
			asset(checksumFile),
		},
	}
	if _, err := selectUpdateAssets(windowsArm64, "windows", "arm64", "1.0.0"); err != nil {
		t.Fatal(err)
	}

	wrongRepo := valid
	wrongRepo.Assets = append([]githubAsset(nil), valid.Assets...)
	wrongRepo.Assets[0].BrowserDownloadURL = "https://github.com/someone-else/termius-backup/releases/download/v1.1.0/tb-linux-amd64"
	if _, err := selectUpdateAssets(wrongRepo, "linux", "amd64", "1.0.0"); err == nil {
		t.Fatal("accepted binary from a different repository")
	}

	wrongTag := valid
	wrongTag.TagName = "latest"
	if _, err := selectUpdateAssets(wrongTag, "linux", "amd64", "1.0.0"); err == nil {
		t.Fatal("accepted non-semver tag")
	}

	if _, err := selectUpdateAssets(valid, "linux", "amd64", "2.0.0"); err == nil {
		t.Fatal("accepted version downgrade")
	}

	duplicate := valid
	duplicate.Assets = append(append([]githubAsset(nil), valid.Assets...), valid.Assets[0])
	if _, err := selectUpdateAssets(duplicate, "linux", "amd64", "1.0.0"); err == nil {
		t.Fatal("accepted duplicate asset")
	}
}

func TestDownloadVerifiedBinaryRejectsTamperedPayload(t *testing.T) {
	const binaryName = "tb-linux-amd64"
	payload := []byte("trusted binary bytes")
	sum := sha256.Sum256([]byte("different bytes"))
	manifest := []byte(fmt.Sprintf("%x  %s\n", sum, binaryName))
	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		body := payload
		if strings.HasSuffix(req.URL.Path, checksumFile) {
			body = manifest
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Body:       io.NopCloser(bytes.NewReader(body)),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})
	assets := updateAssets{
		tag: "v1.1.0",
		binary: githubAsset{
			Name:               binaryName,
			BrowserDownloadURL: "https://github.com/Gerrproger/termius-backup/releases/download/v1.1.0/" + binaryName,
		},
		checksums: githubAsset{
			Name:               checksumFile,
			BrowserDownloadURL: "https://github.com/Gerrproger/termius-backup/releases/download/v1.1.0/" + checksumFile,
		},
	}
	client := &http.Client{Transport: transport}
	if _, err := downloadVerifiedBinary(client, assets); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("tampered payload accepted: %v", err)
	}
}

func TestChecksumManifestRejectsMismatchedAndDuplicateAssets(t *testing.T) {
	const binaryName = "tb-linux-amd64"
	sum := strings.Repeat("a", sha256.Size*2)
	for _, manifest := range []string{
		sum + "  tb-linux-arm64\n",
		sum + "  " + binaryName + "\n" + sum + "  " + binaryName + "\n",
		"not-a-sha256  " + binaryName + "\n",
		sum + "  ../" + binaryName + "\n",
	} {
		if _, err := checksumForAsset([]byte(manifest), binaryName); err == nil {
			t.Fatalf("accepted invalid checksum manifest %q", manifest)
		}
	}
}

func TestUpdateRedirectAllowlist(t *testing.T) {
	const tag = "v1.1.0"
	const binaryName = "tb-linux-amd64"
	allowed := []string{
		"https://github.com/Gerrproger/termius-backup/releases/download/v1.1.0/tb-linux-amd64",
		"https://release-assets.githubusercontent.com/github-production-release-asset/1",
		"https://objects.githubusercontent.com/github-production-release-asset/1?signature=abc",
	}
	for _, raw := range allowed {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if err := validateReleaseRedirect(u, tag, binaryName); err != nil {
			t.Errorf("rejected expected redirect %q: %v", raw, err)
		}
	}

	rejected := []string{
		"http://github.com/Gerrproger/termius-backup/releases/download/v1.1.0/tb-linux-amd64",
		"https://evil.example/tb-linux-amd64",
		"https://github.com/Gerrproger/other/releases/download/v1.1.0/tb-linux-amd64",
		"https://user@github.com/Gerrproger/termius-backup/releases/download/v1.1.0/tb-linux-amd64",
	}
	for _, raw := range rejected {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if err := validateReleaseRedirect(u, tag, binaryName); err == nil {
			t.Errorf("accepted unsafe redirect %q", raw)
		}
	}

	apiURL, _ := url.Parse("https://api.github.com/repos/Gerrproger/termius-backup/releases/latest")
	if err := validateReleaseAPIURL(apiURL); err != nil {
		t.Fatal(err)
	}
}

func TestReleaseWorkflowPinsActionsAndScopesPermissions(t *testing.T) {
	workflow, err := os.ReadFile(filepath.Join(".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(workflow)
	pinnedUse := regexp.MustCompile(`^\s*(?:-\s*)?uses: [^@\s]+@[0-9a-f]{40}(?:\s+#.*)?$`)
	usesCount := 0
	for _, line := range strings.Split(text, "\n") {
		if !strings.Contains(line, "uses:") {
			continue
		}
		usesCount++
		if !pinnedUse.MatchString(line) {
			t.Fatalf("action is not pinned to a full commit: %s", line)
		}
	}
	if usesCount != 5 {
		t.Fatalf("found %d pinned actions, want 5", usesCount)
	}
	if strings.Count(text, "persist-credentials: false") != 1 {
		t.Fatal("checkout does not explicitly disable credential persistence")
	}
	if strings.Count(text, "contents: write") != 1 {
		t.Fatal("release workflow must grant contents: write only once")
	}
}

func TestInstallersRestrictRedirects(t *testing.T) {
	bashInstaller, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	powershellInstaller, err := os.ReadFile("install.ps1")
	if err != nil {
		t.Fatal(err)
	}

	bash := string(bashInstaller)
	for _, required := range []string{
		"--max-redirs 0",
		"api.github.com/repos/${REPO}/releases/latest",
		"github.com/${REPO}/releases/download/${tag}/${asset}",
		"release-assets.githubusercontent.com/",
		"objects.githubusercontent.com/",
		`Unsafe update URL or redirect`,
	} {
		if !strings.Contains(bash, required) {
			t.Errorf("install.sh is missing redirect guard %q", required)
		}
	}
	powershell := string(powershellInstaller)
	for _, required := range []string{
		"AllowAutoRedirect = $false",
		`$Uri.Host -eq "api.github.com"`,
		`$Uri.Host -eq "github.com"`,
		`"release-assets.githubusercontent.com"`,
		`"objects.githubusercontent.com"`,
		"Unsafe update URL or redirect",
	} {
		if !strings.Contains(powershell, required) {
			t.Errorf("install.ps1 is missing redirect guard %q", required)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}
