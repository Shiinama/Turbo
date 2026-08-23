# 在 Docker 上运行 Turbo Node

这两个离线包适用于任何能够运行 Linux Docker 容器的兼容设备，包括 NAS、Linux 主机、迷你电脑和 Raspberry Pi：

- `Turbo-docker-node-amd64.zip`：Intel/AMD `x86_64` 设备
- `Turbo-docker-node-arm64.zip`：64 位 ARM 设备，包括运行 64 位系统的 Raspberry Pi 3/4/5 或 Zero 2 W

运行 `uname -m` 可以确认主机架构：`x86_64` 使用 amd64 包，`aarch64` 使用 arm64 包。`armv7l` 是 32 位系统，不能运行这两个包。

Turbo Node 只会主动连接 Server，不需要在设备或路由器上开放任何入站端口。

## 1. 核对并导入镜像

把 ZIP 内的所有文件解压到同一个目录，然后进入该目录：

```sh
sha256sum -c turbo-node-image.tar.sha256
docker load -i turbo-node-image.tar
docker image inspect turbo-node:offline-v1 \
  --format '{{.Os}}/{{.Architecture}} {{.Config.User}}'
```

amd64 包应输出 `linux/amd64 65532:65532`，arm64 包应输出 `linux/arm64 65532:65532`。

如果系统没有 `sha256sum`，可以运行：

```sh
openssl dgst -sha256 turbo-node-image.tar
```

并与 `turbo-node-image.tar.sha256` 中的哈希比较。

## 2. 首次启动并自动注册

```sh
docker compose config --quiet
docker compose up -d
docker compose ps
docker compose logs --tail=100 turbo-node
```

如果设备使用旧版 Compose，把上述命令中的 `docker compose` 改成 `docker-compose`。

首次启动时，Turbo Node 会自动生成随机 Node ID，并保存在名为 `turbo-node-data` 的 Docker volume 中。日志会显示该 ID；出现 `Connected to node server` 后，新节点应在 Turbo Server 管理页显示为 Active，并自动获得自己的 SOCKS5 凭证。

确认身份 volume 已创建：

```sh
docker volume inspect turbo-node-data
```

## 3. 验证专属 SOCKS5

在 Turbo Server 管理页找到日志中显示的 Node ID，复制它的 Proxy URL。然后在可以访问 Server SOCKS5 端口的设备上运行：

```sh
curl --proxy 'socks5h://USERNAME:PASSWORD@SERVER:PORT' https://api.ipify.org
```

返回的公网 IP 应当是运行 Turbo Node 的网络出口 IP。该节点离线时，它的专属凭证不会自动切换到其他节点。

## 日常操作

查看状态和日志：

```sh
docker compose ps
docker compose logs -f --tail=100 turbo-node
```

重启或升级后，Node ID 保持不变：

```sh
docker compose restart turbo-node
```

停止并移除容器，但保留 Node ID：

```sh
docker compose down
```

如需删除导入的镜像：

```sh
docker image rm turbo-node:offline-v1
```

## 不要删除身份 volume

不要运行 `docker compose down -v`，也不要删除或复制 `turbo-node-data` volume。删除 volume 后，下次启动会生成新的 Node ID，并在 Server 上注册成一个新节点；把 volume 复制到另一台设备则会造成两台设备互相抢占同一个节点身份。

只有在确定要放弃旧身份时，才执行：

```sh
docker compose down
docker volume rm turbo-node-data
```

## 当前分发边界

- 仅支持 SOCKS5 TCP `CONNECT`，不支持 UDP。
- 当前模式与桌面客户端一样，节点首次连接即可自动注册，不使用邀请码。
- 离线包适合直接发给可信用户，不应上传到不受控的公开下载站。
