package main

import (
	"bufio"
	"crypto/sha1"
	"dedup-system/chunker"
	"dedup-system/config"
	"dedup-system/meta"
	"dedup-system/store"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxRecipeBaseNameLen = 96

// --- 辅助工具：生成唯一配方文件名 ---
func GenerateRecipeName(originalPath string) (string, error) {
	absPath, err := filepath.Abs(originalPath)
	if err != nil {
		return "", err
	}
	sum := sha1.Sum([]byte(absPath))
	base := sanitizeRecipeBase(filepath.Base(absPath))
	if len(base) > maxRecipeBaseNameLen {
		base = base[:maxRecipeBaseNameLen]
	}
	return fmt.Sprintf("%s-%s.recipe", base, hex.EncodeToString(sum[:])), nil
}

func generateLegacyRecipeName(originalPath string) (string, error) {
	absPath, err := filepath.Abs(originalPath)
	if err != nil {
		return "", err
	}
	safeName := strings.ReplaceAll(absPath, ":", "")
	safeName = strings.ReplaceAll(safeName, "/", "-")
	safeName = strings.ReplaceAll(safeName, "\\", "-")
	return safeName + ".recipe", nil
}

func sanitizeRecipeBase(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	lastDash := false
	for _, r := range name {
		isAlphaNum := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		switch {
		case isAlphaNum || r == '.' || r == '_':
			b.WriteRune(r)
			lastDash = false
		case r == '-':
			if !lastDash {
				b.WriteRune(r)
				lastDash = true
			}
		default:
			if !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	base := strings.Trim(b.String(), "-.")
	if base == "" {
		return "file"
	}
	return base
}

func resolveRecipePath(recipeDir string, inputName string) (string, error) {
	tryPathA := filepath.Join(recipeDir, inputName)
	if _, err := os.Stat(tryPathA); err == nil {
		return tryPathA, nil
	}

	safeName, err := GenerateRecipeName(inputName)
	if err == nil {
		tryPathB := filepath.Join(recipeDir, safeName)
		if _, err := os.Stat(tryPathB); err == nil {
			return tryPathB, nil
		}
	}

	legacyName, legacyErr := generateLegacyRecipeName(inputName)
	if legacyErr == nil {
		tryPathC := filepath.Join(recipeDir, legacyName)
		if _, err := os.Stat(tryPathC); err == nil {
			return tryPathC, nil
		}
		if err != nil && os.IsNotExist(err) && safeName != "" {
			return "", fmt.Errorf("找不到配方，尝试路径:\n 1. %s\n 2. %s\n 3. %s", tryPathA, filepath.Join(recipeDir, safeName), tryPathC)
		}
		return "", fmt.Errorf("找不到配方，尝试路径:\n 1. %s\n 2. %s\n 3. %s", tryPathA, filepath.Join(recipeDir, safeName), tryPathC)
	}

	if err != nil {
		return "", err
	}
	return "", fmt.Errorf("找不到配方，尝试路径:\n 1. %s\n 2. %s", tryPathA, filepath.Join(recipeDir, safeName))
}

// --- 统计结构体 (Dedup用) ---
type PerfStats struct {
	TotalOriginalSize int64
	TotalStoredSize   int64
	FileCount         int
	StartTime         time.Time
}

// --- 处理单个文件 ---
func DedupOneFile(fpath string, cfg config.Config, engine store.StorageEngine, stats *PerfStats) error {
	f, err := os.Open(fpath)
	if err != nil {
		return err
	}
	defer f.Close()

	// 1. 准备配方文件
	safeName, err := GenerateRecipeName(fpath)
	if err != nil {
		return err
	}
	recipeFullPath := filepath.Join(cfg.RecipePath, safeName)

	recipeFile, err := os.Create(recipeFullPath)
	if err != nil {
		return fmt.Errorf("无法创建配方文件: %v", err)
	}
	defer recipeFile.Close()

	writer := bufio.NewWriter(recipeFile)

	// 2. 初始化分块
	ck := chunker.NewChunker(cfg.ChunkingMethod, f, cfg.ChunkSize)

	for {
		chunk, err := ck.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}

		sha1Sum := sha1.Sum(chunk.Data)
		sha1Str := hex.EncodeToString(sha1Sum[:])

		// 3. 写入配方
		if _, err := writer.WriteString(sha1Str + "\n"); err != nil {
			return err
		}

		// 4. 统计
		chunkLen := int64(chunk.Length)
		stats.TotalOriginalSize += chunkLen

		// 5. 存储
		_, found, err := engine.Put(chunk, sha1Str)
		if err != nil {
			return err
		}
		if !found {
			stats.TotalStoredSize += chunkLen
		}
	}

	writer.Flush()
	return nil
}

// --- 遍历目录去重 ---
func RunDedup(cfg config.Config, inputPath string) error {
	os.MkdirAll(cfg.StoragePath, 0755)
	os.MkdirAll(cfg.RecipePath, 0755)

	index := make(meta.DedupIndex)
	if cfg.LoadPreviousIndex {
		if idxBytes, err := os.ReadFile(cfg.MetaPath); err == nil {
			json.Unmarshal(idxBytes, &index)
		}
	}

	engine := store.NewStorageEngine(cfg, index)
	defer engine.Close()

	stats := &PerfStats{StartTime: time.Now()}

	walkFunc := func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}

		absPath, _ := filepath.Abs(path)
		absStore, _ := filepath.Abs(cfg.StoragePath)
		absRecipe, _ := filepath.Abs(cfg.RecipePath)

		if strings.Contains(absPath, absStore) || strings.Contains(absPath, absRecipe) {
			return nil
		}

		// fmt.Printf("处理: %s\n", path)
		if err := DedupOneFile(path, cfg, engine, stats); err != nil {
			fmt.Printf("  [错误] %v\n", err)
		} else {
			stats.FileCount++
		}
		return nil
	}

	info, err := os.Stat(inputPath)
	if err != nil {
		return fmt.Errorf("无法访问路径: %v", err)
	}

	if info.IsDir() {
		filepath.Walk(inputPath, walkFunc)
	} else {
		DedupOneFile(inputPath, cfg, engine, stats)
		stats.FileCount = 1
	}

	idxBytes, _ := json.MarshalIndent(index, "", " ")
	os.WriteFile(cfg.MetaPath, idxBytes, 0644)

	PrintDedupReport(cfg, stats)
	return nil
}

func PrintDedupReport(cfg config.Config, stats *PerfStats) {
	duration := time.Since(stats.StartTime)
	seconds := duration.Seconds()
	if seconds == 0 {
		seconds = 0.001
	}

	mbOriginal := float64(stats.TotalOriginalSize) / 1024 / 1024
	mbStored := float64(stats.TotalStoredSize) / 1024 / 1024
	throughput := mbOriginal / seconds

	ratio := 1.0
	if stats.TotalStoredSize > 0 {
		ratio = float64(stats.TotalOriginalSize) / float64(stats.TotalStoredSize)
	} else if stats.TotalOriginalSize > 0 {
		ratio = 9999.0
	}

	fmt.Println("\n========================================================")
	fmt.Println("               去重完成报告 (DEDUPLICATION)             ")
	fmt.Println("========================================================")
	fmt.Printf(" 存储模式          : %s (单文件: %v)\n", cfg.StorageGranularity, cfg.SingleFileMode)
	fmt.Printf(" 文件数量          : %d\n", stats.FileCount)
	fmt.Printf(" 原始大小          : %.2f MB\n", mbOriginal)
	fmt.Printf(" 实际写入          : %.2f MB\n", mbStored)
	fmt.Printf(" 重删率            : %.2f : 1\n", ratio)
	fmt.Printf(" 耗时              : %.4f s\n", seconds)
	fmt.Printf(" 写入吞吐量        : %.2f MB/s\n", throughput)
	fmt.Println("========================================================")
}

// --- 恢复函数 (带性能统计) ---
func Restore(cfg config.Config, inputName string, outputPath string) error {
	// 1. 加载索引
	idxBytes, err := os.ReadFile(cfg.MetaPath)
	if err != nil {
		return fmt.Errorf("missing meta.json")
	}
	var index meta.DedupIndex
	json.Unmarshal(idxBytes, &index)

	// 2. 查找配方
	finalRecipePath, err := resolveRecipePath(cfg.RecipePath, inputName)
	if err != nil {
		return err
	}

	fmt.Printf(">>> 正在从配方恢复: %s\n", filepath.Base(finalRecipePath))

	// 3. 准备恢复
	engine := store.NewStorageEngine(cfg, index)
	defer engine.Close()

	rf, err := os.Open(finalRecipePath)
	if err != nil {
		return err
	}
	defer rf.Close()

	// 自动创建父目录
	os.MkdirAll(filepath.Dir(outputPath), 0755)

	outF, err := os.Create(outputPath)
	if err != nil {
		return err
	}
	defer outF.Close()

	// 4. 恢复循环 & 统计
	scanner := bufio.NewScanner(rf)

	// === 统计变量 ===
	startTime := time.Now()
	var totalRestoredSize int64 = 0
	var chunkCount int = 0
	// ================

	for scanner.Scan() {
		hash := strings.TrimSpace(scanner.Text())
		if hash == "" {
			continue
		}

		locID, ok := index[hash]
		if !ok {
			return fmt.Errorf("数据块丢失: %s", hash)
		}

		data, err := engine.Get(hash, locID)
		if err != nil {
			return err
		}

		n, err := outF.Write(data)
		if err != nil {
			return err
		}

		// 更新统计
		totalRestoredSize += int64(n)
		chunkCount++
	}

	if err := scanner.Err(); err != nil {
		return err
	}

	// 5. 打印恢复报告
	PrintRestoreReport(outputPath, totalRestoredSize, chunkCount, startTime)
	return nil
}

func PrintRestoreReport(outputPath string, totalSize int64, chunks int, startTime time.Time) {
	duration := time.Since(startTime)
	seconds := duration.Seconds()
	if seconds == 0 {
		seconds = 0.001
	}

	mbSize := float64(totalSize) / 1024 / 1024
	throughput := mbSize / seconds

	fmt.Println("\n========================================================")
	fmt.Println("                 恢复完成报告 (RESTORE)                 ")
	fmt.Println("========================================================")
	fmt.Printf(" 输出文件          : %s\n", outputPath)
	fmt.Printf(" 恢复块数          : %d\n", chunks)
	fmt.Printf(" 恢复总大小        : %.2f MB (%d bytes)\n", mbSize, totalSize)
	fmt.Printf(" 耗时              : %.4f s\n", seconds)
	fmt.Printf(" 读取吞吐量        : %.2f MB/s\n", throughput)
	fmt.Println("========================================================")
}

func main() {
	if len(os.Args) < 3 {
		fmt.Println("Usage: go run main.go <config.yaml> <dedup|restore> <args...>")
		return
	}
	cfg, err := config.LoadConfigFromFile(os.Args[1])
	if err != nil {
		panic(err)
	}

	cmd := os.Args[2]
	switch cmd {
	case "dedup":
		if len(os.Args) < 4 {
			fmt.Println("Usage: dedup <input_path>")
			return
		}
		if err := RunDedup(cfg, os.Args[3]); err != nil {
			fmt.Printf("去重失败: %v\n", err)
		}
	case "restore":
		if len(os.Args) < 5 {
			fmt.Println("Usage: restore <input_name_or_path> <output_path>")
			return
		}
		if err := Restore(cfg, os.Args[3], os.Args[4]); err != nil {
			fmt.Printf("恢复失败: %v\n", err)
		}
	default:
		fmt.Printf("未知命令: %s\n", cmd)
	}
}
