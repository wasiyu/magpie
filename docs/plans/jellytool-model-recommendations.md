# Jellytool 模型推荐配置

「快速上手」第二步的模型推荐由一张推荐表决定。推荐表发布在 OSS 上，改推荐不用发新版：

| 环境 | 地址 |
| --- | --- |
| 正式 | `https://yj-airt-prod.oss-cn-shanghai.aliyuncs.com/jellytool/model-recommendations.json` |
| 测试（staging） | `https://yj-airt-prod.oss-cn-shanghai.aliyuncs.com/jellytool/model-recommendations-pre.json` |

安装包里也带一份（`internal/gui/assets/model-recommendations.json`，安装包旁的
`model-recommendations.example.json` 是它的副本），在还没拿到线上推荐表、或者一直没网时使用。

## 推荐规则

- `groups` 的顺序就是优先级。现在是 GPT、DeepSeek、GLM、Kimi、Qwen、豆包、MiniMax；
  Claude、Gemini、混元等不在表里，不推荐，只在「完整目录」里出现。
- 每组有 `complex`（复杂任务档）、`daily`（日常任务档）、`simple`（简单任务档）三个候选列表。
  每一档按组的顺序检查：取这一组候选里**当前 Key 目录有的第一个**，有就展示一张卡，
  一个都没有就跳过这一组。所以 Key 没有 GPT 权限时，看不到任何 GPT 卡片。
- 某一档一个模型都没有，这一档整个不显示；三档都没有时，提示去「完整目录」选择。
- 每一档排第一的卡片标「★ 推荐」。
- 推荐只决定展示，不赋予权限，也不会改动已保存的选择。

## 推荐表格式

```json
{
  "version": 3,
  "refreshMinutes": 360,
  "groups": [
    {
      "id": "glm",
      "name": "GLM",
      "complex": ["glm-5.4", "glm-5.3"],
      "daily": ["glm-5.3-flash"]
    }
  ]
}
```

| 字段 | 含义 |
| --- | --- |
| `version` | 固定为 `3` |
| `refreshMinutes` | 可选。客户端拿到这份表后，隔多少分钟再拉一次，10 到 10080，默认 360（6 小时） |
| `groups[].id` | 组的标识，小写字母、数字和连字符，不能重复 |
| `groups[].name` | 可选，组名，只用于阅读 |
| `complex` / `daily` / `simple` | 可选，该档的候选模型 ID，按顺序取第一个 Key 有的；不填或 `[]` 表示这一组不推荐该档 |

模型 ID 必须和 Jellytoken 接口里的拼写完全一致（区分大小写，比如 `MiniMax-M4`）。
同一个 ID 在整张表里只能出现一次。JSON 不支持注释和末尾逗号。

## 发布一份新的推荐表

1. 改 `internal/gui/assets/model-recommendations.json`（安装包内置的那份，也是线上那份的底稿），
   跑 `node --test internal/gui/tests/jellytool-model-tiers.test.cjs` 和
   `go test -tags jellytool ./internal/gui -run JellytoolModelConfig`。
2. 先复制一份改名为 `model-recommendations-pre.json`，传到测试地址，用预发包确认第二步的展示。
3. 再把 `model-recommendations.json` 原名传到正式地址。`Content-Type` 用 `application/json`，
   HTTP 头加 `Cache-Control: no-cache`。

客户端拿到新表的时间：启动后 20 秒内拉一次；之后打开第二步时，本地副本超过
`refreshMinutes` 才会再拉，新表在下一次打开页面时生效。上传了写错的表（JSON 错误、
字段不认识、ID 重复等）不会生效，客户端继续用上一份正确的表，所以传之前先跑第 1 步的测试。

## 并发

阿里云 OSS 单个文件的读写上限是每秒 2,000 次，这个文件 2–3 KB，带宽不会成为瓶颈。
客户端请求时会带上次拿到的 ETag，表没变时 OSS 只回 304；启动时的拉取加了随机延迟，
同时启动的客户端不会一起请求。被限流或出错时客户端继续用本地副本。以后用户量很大时，
在前面加一层 CDN 即可，地址不变。

## 在本机试一份推荐表

把表写到 Jellytool 数据目录的 `model-recommendations.json`（通常是
`~/.config/jellytool/model-recommendations.json`），刷新页面即可生效。这个文件优先于线上的表，
Jellytool 不会写它，用完记得删掉，否则一直不会用线上的表。写错时推荐区域会报错，文件保留。

升级到这一版时，旧版自动生成的 `version: 1` 或 `version: 2` 配置会被移到
`model-recommendations.json.v1.bak` / `.v2.bak`，因为它的字段（`alwaysShow`、`latest`、
按档列出的条目）已经不用了。
