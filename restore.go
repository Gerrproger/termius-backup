package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

type validatedBackup struct {
	meta  BackupMetadata
	files []restoreFile
}

type restoreFile struct {
	name string
	data []byte
}

func restore(inPath string) {
	if isTermiusRunning() {
		fatalf("Termius is running. Please close it before restoring.\n  %s", closeTermiusHint())
	}

	backup, err := loadValidatedBackup(inPath)
	if err != nil {
		fatalf("%v", err)
	}

	dataDir := getTermiusDataDir()
	if err := validateRestoreDestinations(dataDir, backup.files); err != nil {
		fatalf("unsafe restore destination: %v", err)
	}

	fmt.Printf("Restoring backup from %s (created %s)\n", backup.meta.Hostname, backup.meta.CreatedAt.Format("2006-01-02 15:04"))
	fmt.Printf("This will overwrite your current Termius data. Continue? [y/N]: ")
	var answer string
	fmt.Scanln(&answer)
	if strings.ToLower(answer) != "y" {
		fmt.Println("Restore cancelled.")
		return
	}

	restored, err := extractValidatedBackup(dataDir, backup.files)
	if err != nil {
		fatalf("cannot restore backup: %v", err)
	}

	if backup.meta.LocalKey != "" {
		if err := setKeychainKey(backup.meta.LocalKey); err != nil {
			fatalf("cannot restore encryption key: %v", err)
		}
		fmt.Println("  Restored encryption key")
	}

	fmt.Printf("Restored %d files. You can now open Termius.\n", restored)
}

func loadValidatedBackup(name string) (validatedBackup, error) {
	f, err := os.Open(name)
	if err != nil {
		return validatedBackup{}, fmt.Errorf("cannot open backup file: %w", err)
	}
	defer f.Close()

	return readValidatedBackup(f)
}

func readValidatedBackup(r io.Reader) (validatedBackup, error) {
	gr, err := gzip.NewReader(r)
	if err != nil {
		return validatedBackup{}, fmt.Errorf("invalid backup file (not gzip): %w", err)
	}
	defer gr.Close()

	tr := tar.NewReader(gr)
	result := validatedBackup{}
	seen := make(map[string]string)
	metadataFound := false

	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return validatedBackup{}, fmt.Errorf("error reading backup: %w", err)
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			return validatedBackup{}, fmt.Errorf("invalid backup entry %q: only regular files are allowed", header.Name)
		}
		if header.Size < 0 {
			return validatedBackup{}, fmt.Errorf("invalid backup entry %q: negative size", header.Name)
		}

		name, err := canonicalArchivePath(header.Name)
		if err != nil {
			return validatedBackup{}, err
		}
		if previous, ok := seen[strings.ToLower(name)]; ok {
			return validatedBackup{}, fmt.Errorf("duplicate backup entry %q conflicts with %q", header.Name, previous)
		}
		seen[strings.ToLower(name)] = header.Name

		data, err := io.ReadAll(tr)
		if err != nil {
			return validatedBackup{}, fmt.Errorf("error reading %s from backup: %w", header.Name, err)
		}

		if name == "metadata.json" {
			metadataFound = true
			if err := json.Unmarshal(data, &result.meta); err != nil {
				return validatedBackup{}, fmt.Errorf("invalid metadata in backup: %w", err)
			}
			continue
		}
		result.files = append(result.files, restoreFile{name: name, data: data})
	}

	if !metadataFound || result.meta.Version == "" {
		return validatedBackup{}, errors.New("invalid backup file: no metadata found")
	}
	return result, nil
}

func canonicalArchivePath(raw string) (string, error) {
	if raw == "" || strings.IndexByte(raw, 0) >= 0 {
		return "", fmt.Errorf("invalid backup entry name %q", raw)
	}
	normalized := strings.ReplaceAll(raw, `\`, "/")
	if strings.HasPrefix(normalized, "/") ||
		(len(normalized) >= 2 && normalized[1] == ':' && ((normalized[0] >= 'A' && normalized[0] <= 'Z') || (normalized[0] >= 'a' && normalized[0] <= 'z'))) {
		return "", fmt.Errorf("invalid backup entry %q: absolute paths are not allowed", raw)
	}
	cleaned := path.Clean(normalized)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || cleaned != normalized {
		return "", fmt.Errorf("invalid backup entry %q: path must be canonical and relative", raw)
	}

	if cleaned == "metadata.json" || cleaned == "window-state.json" || cleaned == "Preferences" {
		return cleaned, nil
	}
	for _, prefix := range []string{
		"Local Storage/leveldb/",
		"IndexedDB/file__0.indexeddb.leveldb/",
	} {
		if strings.HasPrefix(cleaned, prefix) {
			file := strings.TrimPrefix(cleaned, prefix)
			if file != "" && !strings.Contains(file, "/") && file != "LOCK" {
				return cleaned, nil
			}
		}
	}
	return "", fmt.Errorf("invalid backup entry %q: path is not part of a Termius backup", raw)
}

func validateRestoreDestinations(dataDir string, files []restoreFile) error {
	root, err := os.OpenRoot(dataDir)
	if err != nil {
		return err
	}
	defer root.Close()

	for _, file := range files {
		if err := validateRestorePath(root, file.name); err != nil {
			return err
		}
	}
	return nil
}

func validateRestorePath(root *os.Root, name string) error {
	parts := strings.Split(name, "/")
	for i := range parts {
		current := filepath.FromSlash(strings.Join(parts[:i+1], "/"))
		info, err := root.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("cannot inspect %q: %w", name, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink component in %q", name)
		}
		if i < len(parts)-1 && !info.IsDir() {
			return fmt.Errorf("non-directory component in %q", name)
		}
		if i == len(parts)-1 && !info.Mode().IsRegular() {
			return fmt.Errorf("destination %q is not a regular file", name)
		}
	}
	return nil
}

func extractValidatedBackup(dataDir string, files []restoreFile) (int, error) {
	root, err := os.OpenRoot(dataDir)
	if err != nil {
		return 0, err
	}
	defer root.Close()

	for i, file := range files {
		if err := validateRestorePath(root, file.name); err != nil {
			return i, err
		}
		name := filepath.FromSlash(file.name)
		if err := root.MkdirAll(filepath.Dir(name), 0700); err != nil {
			return i, fmt.Errorf("cannot create directory for %q: %w", file.name, err)
		}
		if err := writeRootFile(root, name, file.data); err != nil {
			return i, fmt.Errorf("cannot write %q: %w", file.name, err)
		}
	}
	return len(files), nil
}

func writeRootFile(root *os.Root, name string, data []byte) (err error) {
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	tempName := filepath.Join(filepath.Dir(name), ".tb-restore-"+hex.EncodeToString(random[:]))
	temp, err := root.OpenFile(tempName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() {
		temp.Close()
		if err != nil {
			root.Remove(tempName)
		}
	}()

	if _, err = temp.Write(data); err == nil {
		err = temp.Sync()
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}

	if err = root.Rename(tempName, name); err == nil {
		return nil
	}
	if removeErr := root.Remove(name); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
		return err
	}
	err = root.Rename(tempName, name)
	return err
}
