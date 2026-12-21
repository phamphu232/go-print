#!/usr/bin/env bash
set -e

# Configuration
APP_NAME="go-print"
VERSION="$(date +%s)" # hiển thị trong About
LDFLAGS="-s -w -X main.buildVersion=${VERSION}"
BIN_DIR="build"
# Chỉ tạo 3 file .zip trong bin/, mỗi file giải nén ra thư mục go-print/ chứa file chạy.
# Riêng nền tảng đang build (HOST) được giữ thêm bản chưa nén trong bin/.
STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT
case "$(uname -s)" in
    Darwin) HOST="macos" ;;
    Linux) HOST="linux" ;;
    *) HOST="windows" ;;
esac
APP_DIR="${STAGE}/macos/${APP_NAME}/${APP_NAME}.app"
PNG_ICON="icons/app-icon.png" # Đường dẫn file PNG gốc (khuyên dùng 1024x1024)

rm -rf "${BIN_DIR}/${APP_NAME}.app" "${BIN_DIR}/${APP_NAME}.exe" "${BIN_DIR}/${APP_NAME}"
rm -f "${BIN_DIR}"/${APP_NAME}-*.zip "${BIN_DIR}/${APP_NAME}.app.zip"
mkdir -p "${BIN_DIR}"
PWD_BIN="$(cd "${BIN_DIR}" && pwd)"

build_macos() {
echo "==> 1. Biên dịch ứng dụng Go..."
GOOS=darwin GOARCH=arm64 CGO_ENABLED=1 go build -ldflags="${LDFLAGS}" -o "${APP_DIR}/Contents/MacOS/${APP_NAME}" .

echo "==> 2. Tạo thư mục cấu trúc macOS .app..."
mkdir -p "${APP_DIR}/Contents/Resources"

echo "==> 3. Tạo file Info.plist..."
cat <<EOF > "${APP_DIR}/Contents/Info.plist"
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleExecutable</key>
    <string>${APP_NAME}</string>
    <key>CFBundleIdentifier</key>
    <string>com.monotos.biz.${APP_NAME}</string>
    <key>CFBundleName</key>
    <string>${APP_NAME}</string>
    <key>CFBundlePackageType</key>
    <string>APPL</string>
    <key>CFBundleIconFile</key>
    <string>AppIcon</string>
    <key>LSUIElement</key>
    <true/>
</dict>
</plist>
EOF

echo "==> 4. Xử lý Icon..."
if [ -f "$PNG_ICON" ]; then
    echo "Phát hiện $PNG_ICON, tiến hành tạo AppIcon.icns..."
    ICONSET="AppIcon.iconset"
    mkdir -p "$ICONSET"

    # Resize thành các kích thước chuẩn của macOS
    sips -z 16 16     "$PNG_ICON" --out "$ICONSET/icon_16x16.png" > /dev/null
    sips -z 32 32     "$PNG_ICON" --out "$ICONSET/icon_16x16@2x.png" > /dev/null
    sips -z 32 32     "$PNG_ICON" --out "$ICONSET/icon_32x32.png" > /dev/null
    sips -z 64 64     "$PNG_ICON" --out "$ICONSET/icon_32x32@2x.png" > /dev/null
    sips -z 128 128   "$PNG_ICON" --out "$ICONSET/icon_128x128.png" > /dev/null
    sips -z 256 256   "$PNG_ICON" --out "$ICONSET/icon_128x128@2x.png" > /dev/null
    sips -z 256 256   "$PNG_ICON" --out "$ICONSET/icon_256x256.png" > /dev/null
    sips -z 512 512   "$PNG_ICON" --out "$ICONSET/icon_256x256@2x.png" > /dev/null
    sips -z 512 512   "$PNG_ICON" --out "$PNG_ICON" --out "$ICONSET/icon_512x512.png" > /dev/null
    sips -z 1024 1024 "$PNG_ICON" --out "$ICONSET/icon_512x512@2x.png" > /dev/null

    # Chuyển iconset thành icns và copy vào app
    iconutil -c icns "$ICONSET" -o "${APP_DIR}/Contents/Resources/AppIcon.icns"
    rm -rf "$ICONSET"
    echo "Đã gắn Icon vào ứng dụng thành công!"
else
    echo "Cảnh báo: Không tìm thấy file $PNG_ICON, bỏ qua bước tạo Icon."
fi

echo "==> 5. Cập nhật cache hệ thống..."
touch "${APP_DIR}"

echo "==> 6. Đóng gói ZIP chuẩn (Không chứa đường dẫn dư thừa)..."
(cd "${STAGE}/macos" && zip -qr "${PWD_BIN}/${APP_NAME}-macos-arm64.zip" "${APP_NAME}")
echo "==> Hoàn tất! File nén macOS: ${BIN_DIR}/${APP_NAME}-macos-arm64.zip"
}

# macOS cần cgo + macOS SDK (systray dùng Cocoa) và sips/iconutil, nên chỉ build được trên Mac.
if [ "$HOST" = "macos" ]; then
    build_macos
else
    echo "==> Bỏ qua bản macOS: chỉ build được trên máy Mac (cần cgo + macOS SDK)."
fi

echo "==> 7. Biên dịch cho Windows..."
go-winres make
GOOS=windows GOARCH=amd64 CGO_ENABLED=1 CC=x86_64-w64-mingw32-gcc go build -ldflags="${LDFLAGS} -H=windowsgui" -o "${STAGE}/windows/${APP_NAME}/${APP_NAME}.exe" .
echo "Copy thư mục bin (Ghostscript + SumatraPDF 64-bit) vào gói Windows..."
mkdir -p "${STAGE}/windows/${APP_NAME}/bin"
cp bin/gswin64c.exe bin/gsdll64.dll bin/SumatraPDF64.exe "${STAGE}/windows/${APP_NAME}/bin/"
[ -f bin/SumatraPDF-settings.txt ] && cp bin/SumatraPDF-settings.txt "${STAGE}/windows/${APP_NAME}/bin/"
(cd "${STAGE}/windows" && zip -qr "${PWD_BIN}/${APP_NAME}-windows-amd64.zip" "${APP_NAME}")
echo "==> Hoàn tất! File nén Windows: ${BIN_DIR}/${APP_NAME}-windows-amd64.zip"

echo "==> 8. Biên dịch cho Linux..."
# fyne.io/systray trên Linux dùng D-Bus (không cgo) nên cross-compile được từ macOS
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="${LDFLAGS}" -o "${STAGE}/linux/${APP_NAME}/${APP_NAME}" .
(cd "${STAGE}/linux" && zip -qr "${PWD_BIN}/${APP_NAME}-linux-amd64.zip" "${APP_NAME}")
echo "==> Hoàn tất! File nén Linux: ${BIN_DIR}/${APP_NAME}-linux-amd64.zip"

echo "==> 9. Giữ bản chưa nén cho nền tảng đang build (${HOST})..."
case "$HOST" in
    macos) cp -R "${STAGE}/macos/${APP_NAME}/${APP_NAME}.app" "${BIN_DIR}/" ;;
    windows) cp "${STAGE}/windows/${APP_NAME}/${APP_NAME}.exe" "${BIN_DIR}/" ;;
    linux) cp "${STAGE}/linux/${APP_NAME}/${APP_NAME}" "${BIN_DIR}/" ;;
esac