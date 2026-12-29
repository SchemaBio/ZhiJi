# SchemaBio ZhiJi single-image self-hosted deployment

ZhiJi is the somatic oncology analysis platform, completely isolated from YiJian
(germline) in Compose project name, PostgreSQL database/volume, JWT issuer,
container user, and default ports.

In unified `all` mode, Go `zhiji-server` listens on `:3002`, serves `/api/*` and
`/health` directly, and reverse-proxies UI requests to Next.js bound privately
on `127.0.0.1:3001`.

## Defaults (isolated from YiJian)

| Setting | ZhiJi | YiJian |
| --- | --- | --- |
| Product key (`SCHEMABIO_PRODUCT`) | `somatic` | `germline` |
| Compose project | `schemabio-zhiji` | `schemabio-yijian` |
| PostgreSQL database / user | `zhiji` | `octopus` |
| PostgreSQL volume | `zhiji-postgres18-data` | `postgres18-data` |
| PostgreSQL host port | `54322` | `54320` |
| Sepiida host port | `9092` | `9090` |
| Unified web + API port | `3002` | `3000` |
| Standalone Go dev port | `8082` | `8080` |
| Workflows | `schema-somatic` | `schema-germline` |

## Build

```sh
# Using published SchemaBio/Octopus pinned in server/go.mod
docker build -t schemabio/zhiji:latest .

# Using a local unreleased SchemaBio/Octopus checkout
docker build --build-context octopus=../Octopus -t schemabio/zhiji:latest .
```

## Deploy

```sh
cd deploy
bash ./deploy.sh init
# Edit .env to point WORKFLOW_HOST_DIR to your schema-somatic checkout
bash ./deploy.sh check
bash ./deploy.sh install
bash ./deploy.sh credentials
```

## 解读中心的本地预评估及 AI 草稿

总览会在浏览器内核对当前记录的证据、缺失项及质控信息。胚系复用 ClinVar 和人群频率筛查。体细胞结果按各表的质量与支持指标提示复核要点。预评估不产生正式 ACMG 积分、肿瘤临床分层或治疗建议。

自托管部署可在服务端环境中设置以下参数，更新服务并运行项目已有的数据库迁移（新增 assessment_drafts 表）。该功能独立于 Octopus 通用 AI_ENABLED 开关。

| 参数 | 用途 |
| --- | --- |
| ZHIJI_AI_ENDPOINT | 机构授权使用的 OpenAI 兼容 Chat Completions 完整地址，默认仅允许公共 HTTPS |
| ZHIJI_AI_MODEL | 支持 response_format=json_object 的模型名 |
| ZHIJI_AI_KEY | 服务端 Bearer 密钥，免认证的内部模型可留空 |
| AI_ALLOW_PRIVATE_ENDPOINTS | 默认 false。仅在可信内部网络使用私有地址或 HTTP 时设为 true，该设置会放宽网络限制 |

缺少模型或有效地址时仍可使用本地预评估和读取已有草稿。SaaS 版不开启此自托管模型调用。请在启用前确认机构允许将基因组数据交给所选模型处理，使用加密传输并核查模型方的留存策略。

进入结果详情的 AI 评估页后先读取已有草稿。具备解读管理权限且任务未锁定的用户可检查“查看评估依据”后点击生成。仅向模型发送所列字段和参考基因组，不附带任务、样本、行 ID 或人工解读。字段来自浏览器提交的当前行，服务端校验字段白名单和批次，未从原始文件独立复算。模型文本仍需人工核实。

同一任务、执行批次、结果版本、表、行及输入证据复用首次成功生成的草稿，记录模型、时间和请求人。草稿不写入人工结论或报告，删除任务时一并清理。网络异常时先重新打开页签核实是否已保存。多副本并发或上游超时后重试可能产生重复模型费用。
