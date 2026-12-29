// Package appdata resolves Taypza's per-user data directory and migrates data
// from legacy VoiceType/voxtype locations without modifying or deleting it.
package appdata

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"voxtype/internal/envconfig"
)

const (
	// AppName is the user-visible application name and default data directory.
	AppName = "Taypza"

	// EnvDataDir overrides the per-user data directory for testing or portable
	// installs. LegacyEnvDataDir is accepted as a fallback.
	EnvDataDir       = "TAYPZA_DATA_DIR"
	LegacyEnvDataDir = "VOXTYPE_DATA_DIR"

	legacyBrandDir    = "VoiceType"
	legacyInternalDir = "voxtype"
	migrationTempGlob = ".taypza-migrate-*"
)

// Report summarizes a migration pass. Paths are relative to the destination
// data directory and use slash separators.
type Report struct {
	DataDir  string
	Migrated []string
	Skipped  []string
}

// Dir returns the Taypza per-user data directory. TAYPZA_DATA_DIR (or the
// legacy VOXTYPE_DATA_DIR alias) overrides the platform default
// <os.UserConfigDir>/Taypza.
func Dir() (string, error) {
	if override := envconfig.Value(EnvDataDir, LegacyEnvDataDir); override != "" {
		if filepath.IsAbs(override) {
			return filepath.Clean(override), nil
		}
		absolute, err := filepath.Abs(override)
		if err != nil {
			return "", fmt.Errorf("resolve %s: %w", EnvDataDir, err)
		}
		return absolute, nil
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config directory: %w", err)
	}
	if strings.TrimSpace(configDir) == "" {
		return "", errors.New("user config directory is empty")
	}
	return filepath.Join(configDir, AppName), nil
}

// ModelsDir returns Taypza's user-managed model directory.
func ModelsDir() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "models"), nil
}

// SettingsPath returns Taypza's settings file path.
func SettingsPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "settings.json"), nil
}

// DefaultLegacySources lists candidate pre-rebrand data directories in
// precedence order. Missing directories are ignored during migration.
func DefaultLegacySources() []string {
	var sources []string
	if dir, err := os.UserConfigDir(); err == nil && strings.TrimSpace(dir) != "" {
		sources = append(sources,
			filepath.Join(dir, legacyBrandDir),
			filepath.Join(dir, legacyInternalDir),
		)
	}
	if dir, err := os.UserCacheDir(); err == nil && strings.TrimSpace(dir) != "" {
		sources = append(sources,
			filepath.Join(dir, legacyBrandDir),
			filepath.Join(dir, legacyInternalDir),
		)
	}
	if runtime.GOOS == "linux" {
		if dataHome := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); dataHome != "" {
			sources = append(sources,
				filepath.Join(dataHome, legacyBrandDir),
				filepath.Join(dataHome, legacyInternalDir),
			)
		} else if home, err := os.UserHomeDir(); err == nil && home != "" {
			share := filepath.Join(home, ".local", "share")
			sources = append(sources,
				filepath.Join(share, legacyBrandDir),
				filepath.Join(share, legacyInternalDir),
			)
		}
	}
	return uniquePaths(sources)
}

// Prepare creates the new data directory and copies migratable files from all
// legacy locations. Existing Taypza files are never overwritten.
func Prepare() (Report, error) {
	dir, err := Dir()
	if err != nil {
		return Report{}, err
	}
	return Migrate(dir, DefaultLegacySources())
}

// Migrate copies settings.json and models/** from sources into dest. It is
// copy-only: legacy directories are never modified or removed. Existing
// destination files are skipped, temporary files are published atomically via
// a hard link (with a guarded rename fallback), and re-running after an
// interruption finishes any missing copies.
func Migrate(dest string, sources []string) (Report, error) {
	if strings.TrimSpace(dest) == "" {
		return Report{}, errors.New("destination data directory is empty")
	}
	absDest, err := filepath.Abs(dest)
	if err != nil {
		return Report{}, fmt.Errorf("resolve destination data directory: %w", err)
	}
	absDest = filepath.Clean(absDest)
	report := Report{DataDir: absDest}
	if err := os.MkdirAll(absDest, 0o700); err != nil {
		return report, fmt.Errorf("create data directory: %w", err)
	}

	var errs []error
	seenSources := make(map[string]bool)
	for _, source := range sources {
		if strings.TrimSpace(source) == "" {
			continue
		}
		absSource, err := filepath.Abs(source)
		if err != nil {
			errs = append(errs, fmt.Errorf("resolve legacy directory %q: %w", source, err))
			continue
		}
		absSource = filepath.Clean(absSource)
		if samePath(absSource, absDest) {
			continue
		}
		sourceKey := absSource
		if runtime.GOOS == "windows" {
			sourceKey = strings.ToLower(sourceKey)
		}
		if seenSources[sourceKey] {
			continue
		}
		seenSources[sourceKey] = true

		info, err := os.Stat(absSource)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("inspect legacy directory %q: %w", absSource, err))
			continue
		}
		if !info.IsDir() {
			continue
		}

		migrateSettings(absSource, absDest, &report, &errs)
		migrateModels(absSource, absDest, &report, &errs)
	}
	return report, errors.Join(errs...)
}

func migrateSettings(source, dest string, report *Report, errs *[]error) {
	srcPath := filepath.Join(source, "settings.json")
	info, err := os.Lstat(srcPath)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		*errs = append(*errs, fmt.Errorf("inspect legacy settings: %w", err))
		return
	}
	if !info.Mode().IsRegular() {
		report.Skipped = append(report.Skipped, "settings.json")
		return
	}
	dstPath := filepath.Join(dest, "settings.json")
	copied, err := copyFileNoClobber(srcPath, dstPath)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("migrate settings.json: %w", err))
		return
	}
	if copied {
		report.Migrated = append(report.Migrated, "settings.json")
	} else {
		report.Skipped = append(report.Skipped, "settings.json")
	}
}

func migrateModels(source, dest string, report *Report, errs *[]error) {
	srcModels := filepath.Join(source, "models")
	info, err := os.Stat(srcModels)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		*errs = append(*errs, fmt.Errorf("inspect legacy models: %w", err))
		return
	}
	if !info.IsDir() {
		return
	}

	walkErr := filepath.WalkDir(srcModels, func(path string, entry fs.DirEntry, entryErr error) error {
		if entryErr != nil {
			*errs = append(*errs, fmt.Errorf("walk legacy models: %w", entryErr))
			if entry != nil && entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if isWithin(path, dest) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if path == srcModels {
			return nil
		}
		rel, err := filepath.Rel(srcModels, path)
		if err != nil {
			*errs = append(*errs, fmt.Errorf("resolve legacy model path: %w", err))
			return nil
		}
		reportPath := "models/" + filepath.ToSlash(rel)
		if entry.Type()&os.ModeSymlink != 0 || !entry.Type().IsRegular() && !entry.IsDir() {
			report.Skipped = append(report.Skipped, reportPath)
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		copied, err := copyFileNoClobber(path, filepath.Join(dest, "models", rel))
		if err != nil {
			*errs = append(*errs, fmt.Errorf("migrate %s: %w", reportPath, err))
			return nil
		}
		if copied {
			report.Migrated = append(report.Migrated, reportPath)
		} else {
			report.Skipped = append(report.Skipped, reportPath)
		}
		return nil
	})
	if walkErr != nil {
		*errs = append(*errs, fmt.Errorf("migrate legacy models: %w", walkErr))
	}
}

// copyFileNoClobber copies srcPath to dstPath without overwriting an existing
// destination. The data is fully written and synced to a hidden temporary file
// in the destination directory before being published.
func copyFileNoClobber(srcPath, dstPath string) (bool, error) {
	if _, err := os.Lstat(dstPath); err == nil {
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}

	src, err := os.Open(srcPath)
	if err != nil {
		return false, err
	}
	defer src.Close()
	if info, err := src.Stat(); err != nil {
		return false, err
	} else if !info.Mode().IsRegular() {
		return false, nil
	}

	dir := filepath.Dir(dstPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, err
	}
	tmp, err := os.CreateTemp(dir, migrationTempGlob)
	if err != nil {
		return false, err
	}
	tmpName := tmp.Name()
	closed := false
	defer func() {
		if !closed {
			_ = tmp.Close()
		}
		if tmpName != "" {
			_ = os.Remove(tmpName)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		return false, err
	}
	if _, err := io.Copy(tmp, src); err != nil {
		return false, err
	}
	if err := tmp.Sync(); err != nil {
		return false, err
	}
	if err := tmp.Close(); err != nil {
		return false, err
	}
	closed = true

	linkErr := os.Link(tmpName, dstPath)
	if linkErr == nil {
		_ = os.Remove(tmpName)
		tmpName = ""
		return true, nil
	}
	if errors.Is(linkErr, fs.ErrExist) {
		return false, nil
	}
	if _, err := os.Lstat(dstPath); err == nil {
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	// Filesystems without hard-link support still get an exclusive,
	// post-write publish. The destination was checked immediately above.
	if err := os.Rename(tmpName, dstPath); err != nil {
		return false, err
	}
	tmpName = ""
	return true, nil
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func isWithin(path, parent string) bool {
	rel, err := filepath.Rel(filepath.Clean(parent), filepath.Clean(path))
	if err != nil {
		return false
	}
	return rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func uniquePaths(paths []string) []string {
	seen := make(map[string]bool, len(paths))
	result := make([]string, 0, len(paths))
	for _, path := range paths {
		if strings.TrimSpace(path) == "" {
			continue
		}
		key := filepath.Clean(path)
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, filepath.Clean(path))
	}
	return result
}
