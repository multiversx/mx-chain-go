package main

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"hash"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cockroachdb/pebble/v2"
	"github.com/pelletier/go-toml"
	"github.com/syndtr/goleveldb/leveldb"
	"github.com/syndtr/goleveldb/leveldb/opt"

	"github.com/multiversx/mx-chain-go/config"
)

const (
	pebbleDBType      = "PebbleDB"
	heavyWriteProfile = "heavy-write"
	batchBytes        = 64 << 20
)

type digest struct {
	count uint64
	bytes uint64
	sum   [sha256.Size]byte
}

func main() {
	root := flag.String("root", "", "root of the copied node database to convert")
	backupRoot := flag.String("backup-root", "", "directory outside root where converted LevelDB engines are moved")
	flag.Parse()

	if err := run(*root, *backupRoot); err != nil {
		fmt.Fprintln(os.Stderr, "conversion failed:", err)
		os.Exit(1)
	}
}

func run(root string, backupRoot string) error {
	if root == "" || backupRoot == "" {
		return errors.New("both --root and --backup-root are required")
	}

	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	backupRoot, err = filepath.Abs(backupRoot)
	if err != nil {
		return err
	}
	if root == backupRoot || strings.HasPrefix(backupRoot+string(os.PathSeparator), root+string(os.PathSeparator)) {
		return errors.New("backup-root must be outside root")
	}
	if _, err = os.Stat(backupRoot); err == nil {
		return fmt.Errorf("backup-root already exists: %s", backupRoot)
	} else if !os.IsNotExist(err) {
		return err
	}

	configPaths, err := levelDBConfigPaths(root)
	if err != nil {
		return err
	}
	if len(configPaths) == 0 {
		return errors.New("no LevelDB config files found")
	}

	fmt.Printf("found %d LevelDB storage units\n", len(configPaths))
	started := time.Now()
	for index, configPath := range configPaths {
		fmt.Printf("[%d/%d] %s\n", index+1, len(configPaths), configPath)
		if err = convertStorageUnit(root, backupRoot, configPath); err != nil {
			return fmt.Errorf("%s: %w", configPath, err)
		}
	}

	fmt.Printf("converted %d storage units in %s\n", len(configPaths), time.Since(started).Round(time.Second))
	return nil
}

func levelDBConfigPaths(root string) ([]string, error) {
	paths := make([]string, 0)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || entry.Name() != "config.toml" {
			return nil
		}

		cfg, err := readDBConfig(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		if cfg.Type == "LvlDB" || cfg.Type == "LvlDBSerial" {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Strings(paths)
	return paths, nil
}

func convertStorageUnit(root string, backupRoot string, configPath string) error {
	cfg, err := readDBConfig(configPath)
	if err != nil {
		return err
	}
	unitDir := filepath.Dir(configPath)
	engineDirs, err := engineDirectories(unitDir, cfg.NumShards)
	if err != nil {
		return err
	}
	if len(engineDirs) == 0 {
		return errors.New("no LevelDB engine directories found")
	}

	for _, engineDir := range engineDirs {
		if err = convertEngine(root, backupRoot, engineDir); err != nil {
			return err
		}
	}

	cfg.Type = pebbleDBType
	cfg.PebbleProfile = heavyWriteProfile
	return writeDBConfigAtomically(configPath, cfg)
}

func engineDirectories(unitDir string, numShards int32) ([]string, error) {
	if numShards < 2 {
		if _, err := os.Stat(filepath.Join(unitDir, "CURRENT")); err != nil {
			return nil, fmt.Errorf("LevelDB CURRENT missing in %s: %w", unitDir, err)
		}
		return []string{unitDir}, nil
	}

	dirs := make([]string, 0, numShards)
	for shard := int32(0); shard < numShards; shard++ {
		path := filepath.Join(unitDir, strconv.FormatInt(int64(shard), 10))
		if _, err := os.Stat(filepath.Join(path, "CURRENT")); err != nil {
			return nil, fmt.Errorf("LevelDB CURRENT missing in %s: %w", path, err)
		}
		dirs = append(dirs, path)
	}
	return dirs, nil
}

func convertEngine(root string, backupRoot string, sourcePath string) error {
	relative, err := filepath.Rel(root, sourcePath)
	if err != nil || relative == "." || strings.HasPrefix(relative, "..") {
		return fmt.Errorf("invalid source path %s relative to %s", sourcePath, root)
	}

	targetPath := sourcePath + ".pebble-converting"
	backupPath := filepath.Join(backupRoot, relative)
	if _, err = os.Stat(targetPath); !os.IsNotExist(err) {
		return fmt.Errorf("temporary target already exists: %s", targetPath)
	}
	if _, err = os.Stat(backupPath); !os.IsNotExist(err) {
		return fmt.Errorf("backup target already exists: %s", backupPath)
	}

	started := time.Now()
	sourceDigest, err := copyLevelDBToPebble(sourcePath, targetPath)
	if err != nil {
		return err
	}
	targetDigest, err := digestPebble(targetPath)
	if err != nil {
		return err
	}
	if sourceDigest != targetDigest {
		return fmt.Errorf("verification mismatch: source=%+v target=%+v", sourceDigest, targetDigest)
	}

	if err = os.MkdirAll(filepath.Dir(backupPath), 0700); err != nil {
		return err
	}
	if err = os.Rename(sourcePath, backupPath); err != nil {
		return err
	}
	if err = os.Rename(targetPath, sourcePath); err != nil {
		_ = os.Rename(backupPath, sourcePath)
		return err
	}

	fmt.Printf("  converted %s: %d keys, %.2f GiB, %s\n",
		relative,
		sourceDigest.count,
		float64(sourceDigest.bytes)/(1<<30),
		time.Since(started).Round(time.Second),
	)
	return nil
}

func copyLevelDBToPebble(sourcePath string, targetPath string) (digest, error) {
	source, err := leveldb.OpenFile(sourcePath, &opt.Options{ReadOnly: true})
	if err != nil {
		return digest{}, err
	}
	defer source.Close()

	target, err := pebble.Open(targetPath, pebbleOptions(true))
	if err != nil {
		return digest{}, err
	}
	targetOpen := true
	defer func() {
		if targetOpen {
			_ = target.Close()
		}
	}()

	hasher := sha256.New()
	result := digest{}
	batch := target.NewBatch()
	batchSize := 0
	iterator := source.NewIterator(nil, nil)
	for iterator.Next() {
		key := iterator.Key()
		value := iterator.Value()
		updateDigest(hasher, &result, key, value)
		if err = batch.Set(key, value, nil); err != nil {
			iterator.Release()
			_ = batch.Close()
			return digest{}, err
		}
		batchSize += len(key) + len(value)
		if batchSize >= batchBytes {
			if err = batch.Commit(pebble.NoSync); err != nil {
				iterator.Release()
				_ = batch.Close()
				return digest{}, err
			}
			_ = batch.Close()
			batch = target.NewBatch()
			batchSize = 0
		}
	}
	if err = iterator.Error(); err != nil {
		iterator.Release()
		_ = batch.Close()
		return digest{}, err
	}
	iterator.Release()
	if batch.Len() > 0 {
		if err = batch.Commit(pebble.NoSync); err != nil {
			_ = batch.Close()
			return digest{}, err
		}
	}
	_ = batch.Close()
	if err = target.Flush(); err != nil {
		return digest{}, err
	}
	if err = target.Close(); err != nil {
		return digest{}, err
	}
	targetOpen = false
	copy(result.sum[:], hasher.Sum(nil))
	return result, nil
}

func digestPebble(path string) (digest, error) {
	db, err := pebble.Open(path, pebbleOptions(false))
	if err != nil {
		return digest{}, err
	}
	defer db.Close()

	iterator, err := db.NewIter(nil)
	if err != nil {
		return digest{}, err
	}
	hasher := sha256.New()
	result := digest{}
	for valid := iterator.First(); valid; valid = iterator.Next() {
		updateDigest(hasher, &result, iterator.Key(), iterator.Value())
	}
	if err = iterator.Error(); err != nil {
		_ = iterator.Close()
		return digest{}, err
	}
	if err = iterator.Close(); err != nil {
		return digest{}, err
	}
	copy(result.sum[:], hasher.Sum(nil))
	return result, nil
}

func updateDigest(hasher hash.Hash, result *digest, key []byte, value []byte) {
	var lengths [16]byte
	binary.LittleEndian.PutUint64(lengths[:8], uint64(len(key)))
	binary.LittleEndian.PutUint64(lengths[8:], uint64(len(value)))
	_, _ = hasher.Write(lengths[:])
	_, _ = hasher.Write(key)
	_, _ = hasher.Write(value)
	result.count++
	result.bytes += uint64(len(key) + len(value))
}

func pebbleOptions(disableWAL bool) *pebble.Options {
	return &pebble.Options{
		DisableWAL:                  disableWAL,
		MemTableSize:                32 << 20,
		MemTableStopWritesThreshold: 2,
		L0CompactionThreshold:       2,
		L0StopWritesThreshold:       24,
		CompactionConcurrencyRange: func() (int, int) {
			return 1, 4
		},
		WALBytesPerSync:    512 << 10,
		FormatMajorVersion: pebble.FormatTableFormatV6,
		MaxOpenFiles:       1000,
	}
}

func readDBConfig(path string) (*config.DBConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg := &config.DBConfig{}
	if err = toml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func writeDBConfigAtomically(path string, cfg *config.DBConfig) error {
	data, err := toml.Marshal(cfg)
	if err != nil {
		return err
	}
	temporary := path + ".tmp"
	if err = os.WriteFile(temporary, data, 0600); err != nil {
		return err
	}
	if err = os.Rename(temporary, path); err != nil {
		return err
	}
	return nil
}
