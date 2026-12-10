#!/bin/bash
# ============================================================
# SimpleMaaS 免 Docker 安装脚本（需要 root）
# 将后端二进制安装到 /opt/maas，前端静态文件到 /opt/maas/static，
# 环境变量到 /etc/maas/maas.env，并注册 systemd 服务。
# ============================================================

set -e

RED='\033[0;31m'; GREEN='\033[0;32m'; YELLOW='\033[1;33m'; NC='\033[0m'
info() { echo -e "${GREEN}[INFO]${NC} $*"; }
warn() { echo -e "${YELLOW}[WARN]${NC} $*"; }
error() { echo -e "${RED}[ERROR]${NC} $*"; exit 1; }

[ "$(id -u)" = "0" ] || error "请使用 root 或 sudo 运行"

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
INSTALL_DIR=/opt/maas
CONF_DIR=/etc/maas

[ -f "$SCRIPT_DIR/maas-server" ] || error "未找到 maas-server 二进制，请在解压后的包目录中运行"
[ -d "$SCRIPT_DIR/static" ] || error "未找到 static 前端目录"

info "安装到 $INSTALL_DIR ..."
mkdir -p "$INSTALL_DIR/config" "$CONF_DIR"
cp -f "$SCRIPT_DIR/maas-server" "$INSTALL_DIR/"
chmod +x "$INSTALL_DIR/maas-server"
cp -f "$SCRIPT_DIR/config/config.yaml" "$INSTALL_DIR/config/"
rm -rf "$INSTALL_DIR/static"
cp -r "$SCRIPT_DIR/static" "$INSTALL_DIR/static"

if [ ! -f "$CONF_DIR/maas.env" ]; then
    cp "$SCRIPT_DIR/maas.env.example" "$CONF_DIR/maas.env"
    chmod 600 "$CONF_DIR/maas.env"
    warn "已生成 $CONF_DIR/maas.env"
else
    info "保留已有配置 $CONF_DIR/maas.env"
fi

info "注册 systemd 服务 maas-backend ..."
cp -f "$SCRIPT_DIR/maas-backend.service" /etc/systemd/system/
systemctl daemon-reload
systemctl enable maas-backend >/dev/null 2>&1 || true

cat <<EOF

===============================================
安装完成。接下来：

1) 编辑配置（填入已有 PG / Redis 地址与密码）：
     vim $CONF_DIR/maas.env

2) 启动并检查：
     systemctl start maas-backend
     systemctl status maas-backend
     curl http://127.0.0.1:8080/health

3) Nginx 配置参考包内 nginx-native.conf.example：
     静态目录 $INSTALL_DIR/static
     反向代理 http://127.0.0.1:8080

默认管理员：admin / maas123456（登录后请修改密码）
===============================================
EOF
