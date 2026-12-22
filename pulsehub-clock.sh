#!/bin/sh
set -eu

fail() { echo "$*" >&2; exit 1; }
test -f compose.yaml && test -f .env || fail "请在 Hub-Docker 目录执行。"
test -z "${COMPOSE_FILE:-}" || fail "使用了自定义 COMPOSE_FILE，请按说明手动合并或移除 Clock。"
for other in compose.override.yml docker-compose.override.yaml docker-compose.override.yml; do
    test ! -e "$other" || fail "已有 $other，请手动合并或移除 Clock。"
done
override=compose.override.yaml
folder=plugins/clock
archive=PulseHub-Clock.zip
compose() { docker compose -f compose.yaml -f "$override" "$@"; }

# Only move an override shipped by Clock. A shared file must be edited manually.
identify() {
    test -f "$override" && test -d "$folder" || fail "未找到标准 Clock 安装，请检查目录或备份。"
    test ! -L "$override" && test ! -L plugins && test ! -L "$folder" || fail "请手动检查符号链接。"
    digest=$(tr -d '\r' < "$override" | sha256sum)
    case "${digest%% *}" in
        711bbcaab47e80c3684fd70ed671f849d55db812c818e7b4469b5a3f513fc2be) layout=legacy_single ;;
        f39e388f5f2cb477e906ef053f5e9559ca1b61d588d90b0869ea6189304bc164) layout=legacy ;;
        7d89f90385a39a8ae1a31c597364061f6969c400e639c80b258689c5e21e959f) layout=current ;;
        f371fffecf09e5c75a0dbd4681ad0adc140c9ff06b34a1f10e97f8d010546bbd) layout=current ;;
        *) fail "覆盖文件有修改或来自其他版本。未停止服务，请按说明手动处理共享配置。" ;;
    esac
    compose config --quiet
}

case "${1:-help}" in
    install)
        test -f "$archive" || fail "请将 $archive 放在当前目录。"
        test ! -e "$override" && test ! -e "$folder" && test ! -L plugins || fail "已有插件或覆盖文件，请先阅读升级或卸载说明。"
        test -f data/dashboard.json && grep -q 'PULSE_PLUGIN_DIR' compose.yaml || fail "请先启动带插件菜单的新版 Hub。"
        docker compose -f compose.yaml config --quiet
        unzip -n "$archive" "$override" 'plugins/clock/*'
        install -d -m 0750 -o 10001 -g 10001 "$folder/state"
        chmod 644 "$folder/clock.json" "$folder/plugin.json"
        echo "请编辑 plugins/clock/clock.json 填写设备内网 IP，再执行 sudo sh pulsehub-clock.sh up"
        ;;
    up)
        identify
        test "$layout" = current || fail "旧版 Clock 请先按联合升级说明操作。"
        compose build clock
        transport=$(compose run --rm --no-deps -T clock check)
        # Only the packaged listener gets NET_RAW, and only for enabled L2 devices.
        caps=NET_BIND_SERVICE
        if test "$transport" = L2; then caps="NET_BIND_SERVICE, NET_RAW"; fi
        if ! grep -Fq "cap_add: [$caps]" "$override"; then
            tmp=$(mktemp ./clock-compose-XXXXXXXX)
            trap 'rm -f "$tmp"' EXIT
            sed "s/cap_add: \[NET_BIND_SERVICE.*\]/cap_add: [$caps]/" "$override" > "$tmp"
            docker compose -f compose.yaml -f "$tmp" config --quiet
            chmod 644 "$tmp"
            mv "$tmp" "$override"
            trap - EXIT
        fi
        compose up -d --no-deps --force-recreate --no-build clock clock-ptp
        compose ps clock clock-ptp
        ;;
    uninstall)
        identify
        docker compose -f compose.yaml config --quiet
        backup=$(mktemp -d ./clock-backup-XXXXXXXX)
        echo "Clock 备份目录为 $backup"
        if test "$layout" = legacy_single; then
            compose rm -sf clock
        else
            compose rm -sf clock-ptp clock
        fi
        mv "$override" "$backup/"
        mv "$folder" "$backup/clock"
        if test "$layout" != current; then
            echo "正在恢复 Hub 的管理端口。"
            docker compose -f compose.yaml up -d --no-build --no-deps hub || fail "请检查端口后执行 sudo docker compose up -d --no-build --no-deps hub。原配置在 $backup。"
        fi
        echo "已卸载 Clock。设备配置和已有历史保存在 $backup/clock。"
        docker compose -f compose.yaml ps hub
        ;;
    *) fail "用法：sudo sh pulsehub-clock.sh install|up|uninstall" ;;
esac
