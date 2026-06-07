# GitHub 维护说明

## 推荐仓库

- GitHub 用户：`ilivepc88-afk`
- 推荐仓库名：`sre_agent`
- 推荐远端地址：`https://github.com/ilivepc88-afk/sre_agent.git`

## 提交内容范围

建议提交：

- `cmd/`
- `internal/`
- `configs/*.example.json`
- `deploy/`
- `docs/`
- `sql/`
- `go.mod`
- `README.md`
- `.gitignore`

不建议提交：

- `.tools/`
- `.cache/`
- `bin/`
- `dist/`
- 本地真实配置：`configs/agent.json`、`configs/server.json`

## 首次上传

如果 GitHub 上还没有仓库，先创建空仓库：

```text
https://github.com/new
```

仓库名建议：

```text
sre_agent
```

创建时不要勾选 README、.gitignore 或 License，避免和本地首提交冲突。

然后本地执行：

```bash
git remote add origin https://github.com/ilivepc88-afk/sre_agent.git
git branch -M main
git push -u origin main
```

## 后续维护

```bash
git status
git add .
git commit -m "描述本次变更"
git push
```

## 发布包

构建产物默认不进入 Git 仓库。发布包建议通过 GitHub Release 管理：

```text
dist/aiops-agent-mvp-linux-amd64.zip
```

