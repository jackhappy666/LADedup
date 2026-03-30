# tools/deduplication 使用说明

这个目录是一个本地单机去重/恢复工具（非分布式版），支持两种命令：
- `dedup`: 对文件或目录做去重，生成配方并写入存储
- `restore`: 按配方恢复出原文件

## 1. 环境要求

- Go 1.20+（建议）
- 可读写的本地磁盘路径（`storage_path`、`meta_path`、`recipe_path`）

## 2. 快速开始

在仓库根目录执行：

```bash
cd tools/deduplication
go mod tidy
go run main.go config.yaml dedup <输入文件或目录>
go run main.go config.yaml restore <原始输入路径或配方名> <恢复输出路径>
```

示例：

```bash
go run main.go config.yaml dedup /data/input
go run main.go config.yaml restore /data/input/a.txt /data/output/a.txt
```

## 3. 命令格式

程序入口参数固定为：

```bash
go run main.go <config.yaml> <dedup|restore> <args...>
```

具体子命令：

```bash
# 去重
go run main.go config.yaml dedup <input_path>

# 恢复
go run main.go config.yaml restore <input_name_or_path> <output_path>
```

`restore` 的第一个参数支持两种方式：
- 传原始文件路径（程序会自动转换成安全配方名查找）
- 直接传配方文件名（在 `recipe_path` 下查找）

## 4. 配置说明（config.yaml）

核心字段：

- `storage_granularity`: `block` 或 `container`
- `chunking_method`: `fixed` 或 `fastcdc`
- `chunk_size`: 分块大小（字节）
- `container_data_size`: 容器模式数据区大小
- `meta_reserved_size`: 容器模式元数据保留大小
- `cache_size`: 容器缓存数量
- `block_cache_size`: 块缓存数量
- `single_file_mode`: 容器是否合并进单文件
- `persist_data`: 是否持久化数据
- `load_previous_index`: 启动时是否加载旧索引
- `storage_path`: 存储数据目录/文件位置
- `meta_path`: 去重索引文件（JSON）
- `recipe_path`: 配方目录

## 5. 运行后会产生什么

- 去重后：
  - 索引：`meta_path`（例如 `.../meta.json`）
  - 配方：`recipe_path/*.recipe`
  - 存储数据：`storage_path` 对应目录/文件

- 恢复后：
  - 按你传入的 `output_path` 生成恢复文件

同时终端会打印去重/恢复性能报告（大小、耗时、吞吐等）。

## 6. 常见问题

1. `missing meta.json`
- 说明未找到 `meta_path`，先执行一次 `dedup`，并确认 `meta_path` 配置正确。

2. `找不到配方`
- 检查 `recipe_path` 是否正确。
- 如果 `restore` 第一个参数是原始路径，必须与去重时路径一致（用于生成同名安全配方）。

3. 恢复输出目录不存在
- 程序会自动创建 `output_path` 的父目录，但需要具备写权限。
