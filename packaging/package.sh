#!/bin/sh
set -eu

if [ "$(go env GOHOSTOS)" != linux ]; then
    printf '%s\n' '请在 Linux 上运行打包任务。' >&2
    exit 1
fi

case "${1:-}" in
    windows) target=windows arch=amd64 extension=zip ;;
    linux) target=linux arch=$(go env GOHOSTARCH) extension=tar.gz ;;
    *) printf '%s\n' '用法: sh packaging/package.sh windows|linux' >&2; exit 2 ;;
esac

version=$(cat VERSION)
name="devicetool-${version}-${target}-${arch}"
archive="$name.$extension"
mkdir -p dist
work=$(mktemp -d "$PWD/dist/.package.XXXXXX")
# .syso 必须位于主程序包目录才会被链接；只在打包期间存在。
syso=cmd/devicetool-desktop/rsrc_windows_amd64.syso
trap 'rm -rf -- "$work" "$syso"' EXIT
trap 'exit 1' HUP INT TERM
package="$work/$name"
mkdir "$package"
cp VERSION packaging/README.md "$package/"
GOOS=$(go env GOHOSTOS) GOARCH=$(go env GOHOSTARCH) go run ./cmd/devtool catalog > "$package/catalog.json"

fetch_libusb() {
    asset=$1
    checksum=$2
    cached="$PWD/dist/.cache/$asset"
    if ! printf '%s  %s\n' "$checksum" "$cached" | sha256sum --status -c 2>/dev/null; then
        curl --fail --silent --show-error --location --retry 2 \
            "https://github.com/libusb/libusb/releases/download/v1.0.30/$asset" \
            -o "$work/$asset"
        printf '%s  %s\n' "$checksum" "$work/$asset" | sha256sum -c
        mv -- "$work/$asset" "$cached"
    fi
}

if [ "$target" = windows ]; then
    mkdir -p dist/.cache
    fetch_libusb libusb-1.0.30.7z 7fb1dfec805b97983763d7d0ae244320da12add1003d4249c96cc4d586398c79
    sdk="$work/libusb"
    mkdir "$sdk"
    bsdtar -xf "$cached" -C "$sdk" include/libusb.h MinGW64/static/libusb-1.0.a

    fetch_libusb libusb-1.0.30.tar.bz2 fea36f34f9156400209595e300840767ab1a385ede1dc7ee893015aea9c6dbaf
    cp "$cached" "$package/"
    tar -xOf "$cached" libusb-1.0.30/COPYING > "$package/NOTICE-libusb.txt"

    # gousb 通过 pkg-config 获取链接参数。直接给出静态库路径，避免选中同目录的 DLL 导入库。
    cat > "$sdk/libusb-1.0.pc" <<'EOF'
Name: libusb-1.0
Description: libusb Windows amd64 static (MinGW)
Version: 1.0.30
Libs: "${pcfiledir}/MinGW64/static/libusb-1.0.a"
EOF
    export GOOS=windows GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=1
    export CC='uv tool run --from ziglang==0.15.2 python-zig cc -target x86_64-windows-gnu'
    export PKG_CONFIG_LIBDIR="$sdk" PKG_CONFIG_PATH= UV_NO_PROJECT=1
    # 让 Go 构建缓存区分每次暂存的 SDK 路径，避免复用旧的链接参数。
    export CGO_CPPFLAGS="\"-I$sdk/include\""
    # 图标、版本信息和应用清单以 PE 资源嵌入。资源版本只能是数字，测试后缀保留在 ProductVersion 文本中。
    sed -e "s/@NUMERIC@/${version%%-*}.0/g" -e "s/@VERSION@/$version/g" packaging/windows/info.json > "$work/info.json"
    sed -e "s/@NUMERIC@/${version%%-*}.0/g" packaging/windows/app.manifest > "$work/app.manifest"
    wails3 generate syso -arch amd64 -icon packaging/windows/icon.ico \
        -manifest "$work/app.manifest" -info "$work/info.json" -out "$syso"
    # Zig 外链未采用 Go 传入的 -mwindows，直接指定 PE 子系统。
    go build -trimpath -tags production -ldflags "-X main.version=$version -H windowsgui -extldflags=-Wl,--subsystem,windows" \
        -o "$package/devicetool-desktop.exe" ./cmd/devicetool-desktop
    go build -trimpath -o "$package/devtool.exe" ./cmd/devtool
    go build -trimpath -o "$package/rtkcon.exe" ./cmd/rtkcon
    # 包内不带 DLL，任何一个程序仍动态依赖 libusb 都会在用户机器上无法启动。
    for exe in "$package"/*.exe; do
        GOOS=$(go env GOHOSTOS) GOARCH=$(go env GOHOSTARCH) CGO_ENABLED=0 go run ./packaging/checkpe "$exe" libusb-1.0.dll
    done
else
    export GOOS=linux GOARCH="$arch" CGO_ENABLED=1
    go build -trimpath -tags production -ldflags "-X main.version=$version" -o "$package/devicetool-desktop" ./cmd/devicetool-desktop
    go build -trimpath -o "$package/devtool" ./cmd/devtool
    go build -trimpath -o "$package/rtkcon" ./cmd/rtkcon
    cp packaging/70-devicetool.rules "$package/"
fi

# 从暂存目录生成清单，避免把旧产物或本地密钥扫进归档。
(
    cd "$package"
    sha256sum -- * > SHA256SUMS
)
if [ "$target" = windows ]; then
    bsdtar --format zip -cf "$work/$archive" -C "$work" "$name"
    # 在线更新只替换桌面程序，归档内必须只有一个文件。名称与 app/update_source.go 的 updateAssetName 一致。
    bsdtar --format zip -cf "$work/$name-update.zip" -C "$package" devicetool-desktop.exe
    (
        cd "$work"
        sha256sum -- "$name-update.zip" > "$name-update.zip.sha256"
    )
    mv -- "$work/$name-update.zip" "$work/$name-update.zip.sha256" dist/
    printf '%s\n' "dist/$name-update.zip" "dist/$name-update.zip.sha256"
else
    tar -czf "$work/$archive" -C "$work" "$name"
fi
(
    cd "$work"
    sha256sum -- "$archive" > "$archive.sha256"
)
mv -- "$work/$archive" "$work/$archive.sha256" dist/
printf '%s\n' "dist/$archive" "dist/$archive.sha256"
