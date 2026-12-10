#!/bin/bash
# ============================================================
# MaaS Platform 一键部署脚本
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
    source .env 2>/dev/null || true
}

do_deploy() {
    info "开始构建并部署 MaaS Platform..."
    docker compose build --no-cache
    docker compose up -d
    info "部署完成!"
    echo ""
    echo "==============================================="
    echo "  前端管理界面:  http://localhost/${FRONTEND_PORT:-80}"
    echo "  后端 API:      http://localhost:${BACKEND_PORT:-8080}"
    echo "  默认管理员:    admin / ${DEFAULT_ADMIN_PASS:-maas123456}"
    echo "==============================================="
}

case "${1:-install}" in
    install)
        check_docker
        init_env
        do_deploy
        ;;
    start)
        docker compose up -d
        info "已启动"
        ;;
    stop)
        docker compose down
        info "已停止"
        ;;
    restart)
        docker compose down
        docker compose up -d
        info "已重启"
        ;;
    upgrade)
        info "升级中..."
        git pull
        docker compose build --no-cache
        docker compose up -d
        info "升级完成"
        ;;
    logs)
        docker compose logs -f --tail=100
        ;;
    backup)
        info "备份数据库..."
        mkdir -p backups
        docker compose exec postgres pg_dump -U "${POSTGRES_USER:-maas}" "${POSTGRES_DB:-maas_platform}" | gzip > backups/backup_$(date +%Y%m%d_%H%M%S).sql.gz
        info "备份完成"
        ;;
    status)
        docker compose ps
        ;;
    *)
        echo "用法: $0 {install|start|stop|restart|upgrade|logs|backup|status}"
        ;;
esac
