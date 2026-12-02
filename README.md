# MoviePilot-wxproxy

wxproxy 是一个用 Go 实现的企业微信代理，兼容 MoviePilot 使用的企业微信 API。可以将它部署在有固定公网出口 IP 的服务器上，由它向企业微信转发通知请求。首页显示代理入口和企业微信连接状态。

镜像为 `skyllarh/wxproxy:1.0.1`，支持 Linux amd64 和 arm64。 [Docker Hub](https://hub.docker.com/r/skyllarh/wxproxy)

## 先选部署方式

| 你的部署环境 | 选择 | MoviePilot 填写的代理地址 |
| --- | --- | --- |
| 已有 1Panel、OpenResty 或 Nginx，由反代提供公网 HTTPS | [纯 HTTP 模式](#有反向代理推荐) | `https://你的反代域名` |
| 没有反代，MoviePilot 从公网直接访问 wxproxy | [直连 HTTPS](#公网直连) | `https://你的域名:18881` |
| 想先在同一台机器上试跑 | [本机一键启动](#本机一键启动) | 可以先打开首页查看状态 |

## 有反向代理（推荐）

适用于已有 1Panel 或 OpenResty 的服务器。MoviePilot 到反代使用 HTTPS，反代到 wxproxy 使用本机或 Docker 私有网络上的 HTTP。证书由反代管理，wxproxy 无需挂载证书。

将下面内容保存为 `compose.yaml`，或填入 1Panel 的容器编排，再启动。

```yaml
services:
  wxproxy:
    image: skyllarh/wxproxy:1.0.1
    container_name: wxproxy
    restart: unless-stopped
    environment:
      WXPROXY_HTTP_ONLY: "true"
    ports:
      - "127.0.0.1:18880:18880"
```

```sh
docker compose up -d
curl -fsSI http://127.0.0.1:18880/
```

- **反代使用宿主机网络**。把 OpenResty 的上游设为 `http://127.0.0.1:18880`。
- **反代使用 Docker 桥接网络**。把 OpenResty 和 wxproxy 加入同一个自定义 Docker 网络，上游设为 `http://wxproxy:18880`。两者通过容器网络通信时，可以省掉上面 Compose 的 `ports` 段。此时请从同一网络中的反代验证访问。
- 在反代网站上配置域名和 HTTPS 证书。MoviePilot 填反代的公开 HTTPS 地址。

## 公网直连

如果 MoviePilot 直接连接公网服务器，请使用 HTTPS 18881。准备一套客户端信任的证书，并将其放到 `compose.yaml` 同级的 `certs/` 目录。用域名访问时，证书应覆盖该域名。用 IP 地址访问时，证书的 SAN 必须包含该 IP，且 MoviePilot 必须信任证书签发方。

```text
certs/
├── fullchain.pem
└── privkey.pem
```

容器使用 UID/GID 10101。普通 Docker Engine 可在宿主机上将这组文件的所有者设为 `10101:10101`，目录权限设为 `700`，私钥权限设为 `600`，让容器可以读取。使用以下编排启用自有证书：

```yaml
services:
  wxproxy:
    image: skyllarh/wxproxy:1.0.1
    container_name: wxproxy
    restart: unless-stopped
    environment:
      WXPROXY_CERT_DIR: /certs
    ports:
      - "18881:18881"
    volumes:
      - ./certs:/certs:ro
```

```sh
docker compose up -d
curl -fsSI https://你的域名:18881/
```

如入站流量受云安全组或防火墙限制，放行 TCP 18881。使用 IP 证书时，将命令和 MoviePilot 地址里的域名换成对应 IP。续期后替换证书文件并执行 `docker compose restart wxproxy`。

HTTP 会明文传输企业微信应用密钥和令牌。这个编排只将 HTTPS 入口发布到宿主机。

## 本机一键启动

无需先配置证书。以下命令同时开放本机 HTTP 18880 和 HTTPS 18881：

```sh
docker run -d --name wxproxy \
  -p 127.0.0.1:18880:18880 -p 127.0.0.1:18881:18881 \
  skyllarh/wxproxy:1.0.1
```

打开 [HTTP 首页](http://127.0.0.1:18880/) 即可。容器也会在内存中生成用于本机测试的自签名证书，重启后重新生成。浏览器或 MoviePilot 默认不会信任该证书。从源码试跑也可在项目目录执行 `docker compose up -d --build`。

## 配置速查

| 配置 | 默认行为 | 何时设置 |
| --- | --- | --- |
| `WXPROXY_HTTP_ONLY` | `false`，容器同时监听 18880 和 18881 | 有 HTTPS 反代时设置为 `"true"`，只监听 18880 |
| `WXPROXY_CERT_DIR` | 未设置时自动生成自签名证书 | 由 wxproxy 提供受信任的 HTTPS 时，设为证书挂载目录，如 `/certs` |

## 在 MoviePilot 中验证

1. 将 wxproxy 所在服务器访问企业微信时的**公网出口 IP**加入企业微信应用的可信 IP。
2. 在 MoviePilot 中填入上表对应的代理地址，发送一条测试通知。
3. 首页 **OK** 表示当前入口可访问。「企业微信连接」是服务端每 30 秒做一次 HTTPS 探测。收到实际测试通知即可确认整条链路。

遇到 OpenResty 502 时，先从反代所在的主机或容器请求上游地址，并查看 `docker logs --tail 30 wxproxy`。如果使用了 `WXPROXY_CERT_DIR`，启动日志里的 `load HTTPS certificate` 表示需要检查文件名、挂载路径或读取权限。

## 许可证

本项目新增代码采用 [PolyForm Noncommercial License 1.0.0](LICENSE)。可按许可证条款为非商业目的使用、修改和分发。商业使用须另行取得权利人授权。

## 发布与来源

源码和镜像发布步骤见 [PUBLISH.md](PUBLISH.md)。Go 代理核心由本项目实现，接口范围来自 MoviePilot 的企业微信兼容需求。原项目 wxchat-Docker 的 MIT 声明见 [NOTICE-UPSTREAM.txt](NOTICE-UPSTREAM.txt)。
