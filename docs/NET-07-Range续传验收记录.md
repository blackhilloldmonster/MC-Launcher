# NET-07 Range 断点续传验收记录

> 日期：2026-12-17

> 代码：`internal/download/downloader.go`、`internal/download/resume_test.go`

## 实现范围

- 下载前检查目标文件旁是否存在 `<target>.part`。
- 存在部分文件时发送 `Range: bytes=<已有字节>-`。
- 收到 `206 Partial Content` 时校验 `Content-Range` 起始位置，追加写入，并对“已有前缀 + 新字节”重新计算完整 SHA-1/SHA-256。
- 服务器忽略 Range 返回 `200` 时，截断 `.part` 从头下载。
- 收到 `416 Range Not Satisfiable` 时删除 `.part`，改为不带 Range 重新请求。
- 截断响应、网络错误和 IO 错误保留 `.part`，后续重试继续续传。
- 校验失败删除 `.part`，避免把损坏内容当作可续传前缀。
- `.part` 完整且校验通过时直接原子重命名为目标文件。

## 测试证据

`go test ./internal/download` 通过，新增用例：

| 用例 | 场景 | 结果 |
|---|---|---|
| `TestDownloadResumesPartialPart` | 已有 `al`，服务器返回 `206` + `pha` | 最终 `alpha`，服务端收到 `Range: bytes=2-` |
| `TestDownloadRestartsWhenRangeIgnored` | 已有 `al`，服务器忽略 Range 返回 `200` | 截断重下，最终 `alpha` |
| `TestDownloadRange416Restarts` | 已有 `al`，首次 Range 返回 `416` | 删除 `.part` 后无 Range 重下，两次请求完成 |
| `TestDownloadResumesAfterTruncatedResponse` | 首次 `206` 只返回部分字节，第二次从 `bytes=4-` 继续 | 保留 `.part`，第二次续传后最终 `alpha` |

补充验证：

- `go test ./...` 通过。
- `go test -race ./internal/download` 通过。
- `go vet ./...` 通过。
- `make build-amd64`：x86_64，minos 12.0。
- `make build-arm64`：arm64，minos 12.0。

## 边界与限制

- 当前未发送 `If-Range`/ETag；远端内容变化时可能混合旧前缀和新内容，最终 SHA 校验会失败并删除 `.part`，随后重试从头下载。
- 续传依赖服务器正确返回 `Content-Range`；缺失或起始位置不符时会删除 `.part` 并重试。
- 进度统计会把已存在的 `.part` 字节计入当前文件进度，避免 UI 显示从 0 开始。
