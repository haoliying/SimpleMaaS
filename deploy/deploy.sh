#!/bin/bash
# ============================================================
# MaaS Platform 一键部署脚本
# 支持两种模式（由 .env 中 USE_EXTERNAL_DB 决定）：
#   false - 内置 PostgreSQL + Redis 容器（默认）
#   true  - 复用已有 PostgreSQL / Redis，仅启动 backend + frontend
# ============================================================

set -e

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
cd "$SCRIPT_DIR"

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m'

info()  { echo -e "${GREEN}[INFO]${NC} $*"; }
warn()  { echo -e "${YELLOW}[WARN]${NC} $*"; }
error() { echo -e "${RED}[ERROR]${NC} $*"; exit 1; }

# 读取 .env（如果存在）
[ -f .env ] && { set -a; source .env 2>/dev/null; set +a; }

# 根据模式选择 compose 文件
if [ "${USE_EXTERNAL_NGINX:-false}" = "true" ]; then
    COMPOSE_FILE=docker-compose.backend-only.yml
elif [ "${USE_EXTERNAL_DB:-false}" = "true" ]; then
    COMPOSE_FILE=docker-compose.external.yml
else
    COMPOSE_FILE=docker-compose.yml
fi

dc() { docker compose -f "$COMPOSE_FILE" "$@"; }

check_docker() {
    if ! command -v docker &> /dev/null; then
        error "Docker 未安装, 请先安装 Docker 和 Docker Compose"
    fi
    if ! docker compose version &> /dev/null && ! docker-compose version &> /dev/null; then
        error "Docker Compose 未安装"
    fi
}

init_env() {
    if [ ! -f .env ]; then
        cp .env.example .env
        warn "已生成 .env 文件, 请修改密码等敏感配置后重新运行"
        warn "  vim .env"
        exit 0
    fi
    info "部署模式: $COMPOSE_FILE"
}

do_deploy() {
    info "开始构建并部署 MaaS Platform..."
    dc build --no-cache
    dc up -d
    info "部署完成!"
    echo ""
    echo "==============================================="
    if [ "${USE_EXTERNAL_NGINX:-false}" = "true" ]; then
        echo "  仅后端模式已启动 maas-backend (端口 ${BACKEND_PORT:-8080})"
        echo "  前端请自行构建并交给已有 Nginx："
        echo "    cd ../frontend && npm install && npm run build"
        echo "  Nginx 配置参考: deploy/nginx-external.conf.example"
        echo "  后端健康检查:  curl http://localhost:${BACKEND_PORT:-8080}/health"
    else
        echo "  前端管理界面:  http://localhost:${FRONTEND_PORT:-80}"
        echo "  后端 API:      http://localhost:${BACKEND_PORT:-8080}"
        echo "  默认管理员:    ${DEFAULT_ADMIN_USER:-admin} / ${DEFAULT_ADMIN_PASS:-maas123456}"
    fi
    echo "==============================================="
}

case "${1:-install}" in
    install)
        check_docker
        init_env
        do_deploy
        ;;
    start)
        dc up -d
        info "已启动"
        ;;
    stop)
        dc down
        info "已停止"
        ;;
    restart)
        dc down
        dc up -d
        info "已重启"
        ;;
    upgrade)
        info "升级中..."
        git pull 2>/dev/null || warn "非 git 目录，跳过代码更新"
        dc build --no-cache
        dc up -d
        info "升级完成"
        ;;
    logs)
        dc logs -f --tail=100
        ;;
    backup)
        info "备份数据库..."
        mkdir -p backups
        if [ "${USE_EXTERNAL_DB:-false}" = "true" ]; then
            command -v pg_dump &> /dev/null || error "外部模式下需要宿主机安装 pg_dump (postgresql-client)"
            PGPASSWORD="${EXTERNAL_PG_PASSWORD}" pg_dump \
                -h "${EXTERNAL_PG_HOST:-127.0.0.1}" -p "${EXTERNAL_PG_PORT:-5432}" \
                -U "${EXTERNAL_PG_USER:-maas}" "${EXTERNAL_PG_DB:-maas_platform}" \
                | gzip > "backups/backup_$(date +%Y%m%d_%H%M%S).sql.gz"
        else
            dc exec postgres pg_dump -U "${POSTGRES_USER:-maas}" "${POSTGRES_DB:-maas_platform}" | gzip > "backups/backup_$(date +%Y%m%d_%H%M%S).sql.gz"
        fi
        info "备份完成"
        ;;
    status)
        dc ps
        ;;
    *)
        echo "用法: $0 {install|start|stop|restart|upgrade|logs|backup|status}"
        ;;
esac
