# 发布 wxproxy 1.0.1

GitHub 用于发布源码与 Release，Docker Hub 用于分发镜像。Git 标签用 `v1.0.1`，镜像标签用 `1.0.1`。

## 1. 发布到 Docker Hub

启动 Docker Desktop 并在项目目录执行以下命令。已有同名构建器时可复用。

```sh
docker login
docker buildx inspect wxproxy-builder >/dev/null 2>&1 || \
  docker buildx create --name wxproxy-builder --driver docker-container
docker buildx build --builder wxproxy-builder \
  --platform linux/amd64,linux/arm64 \
  --tag skyllarh/wxproxy:1.0.1 \
  --push .
docker buildx imagetools inspect skyllarh/wxproxy:1.0.1
```

确认镜像索引列出 `linux/amd64` 和 `linux/arm64`。 [Docker 登录](https://docs.docker.com/reference/cli/docker/login/) · [Docker Buildx](https://docs.docker.com/reference/cli/docker/buildx/build/)

## 2. 发布到 GitHub

若 GitHub 仓库尚未创建，在 GitHub 创建空仓库 `MoviePilot-wxproxy`，并随源码提交 `LICENSE` 和 `NOTICE-UPSTREAM.txt`。提交 Docker Hub 构建使用的同一份代码，推送 `main` 和 `v1.0.1` 标签。

```sh
git init -b main
git add .
git status --short
git commit -m "Release wxproxy v1.0.1"
git remote add origin https://github.com/YOUR_GITHUB_NAME/MoviePilot-wxproxy.git
git push -u origin main
git tag -a v1.0.1 -m "wxproxy v1.0.1"
git push origin v1.0.1
```

已有 Git 仓库时复用现有仓库和远程地址。在 GitHub Releases 选择 `v1.0.1`，附上镜像地址和 [README](README.md) 中的启动说明。 [GitHub 官方指南](https://docs.github.com/en/migrations/importing-source-code/using-the-command-line-to-import-source-code/adding-locally-hosted-code-to-github)
