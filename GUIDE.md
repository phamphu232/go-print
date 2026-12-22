# go-print – Hướng dẫn cài đặt và sử dụng

go-print là một print server chạy cục bộ trên máy tính. Ứng dụng web (hoặc bất kỳ client HTTP nào) gửi một request chứa URL của file, go-print sẽ tải file về và gửi tới máy in của hệ điều hành.

- Chạy như **service** của hệ điều hành (tự khởi động cùng máy) và có **icon trên khay hệ thống (tray)** để điều khiển.
- Mặc định lắng nghe tại `http://127.0.0.1:9101`.
- Hỗ trợ Windows (Ghostscript / SumatraPDF), macOS và Linux (CUPS).

---

## 1. Cài đặt

### 1.1. Yêu cầu

| Mục | Yêu cầu |
|---|---|
| Go | 1.20 (để build; giữ 1.20 để hỗ trợ Windows 7/8/Server 2012) |
| macOS / Linux | CGO bật (`CGO_ENABLED=1`) cho systray; CUPS (lệnh `lp`) để in |
| Linux | `pkexec` (polkit) để nâng quyền điều khiển service |
| Windows | Không cần cài thêm: Ghostscript và SumatraPDF đã kèm trong thư mục `bin/` |

### 1.2. Build từ source

```bash
# Tải dependencies
go mod download && go mod tidy

# (Windows) nhúng icon + manifest
go install github.com/akavel/rsrc@latest
rsrc -manifest main.manifest -o main.syso

# Build
./build.sh
```

- Kết quả nằm ở `build/<goos>-<goarch>/go-print` (Windows: `go-print.exe`).
- Mặc định `build.sh` chỉ build `darwin/arm64`. Sửa mảng `PLATFORMS` ở đầu file để build nền tảng khác, ví dụ `("windows/amd64" "linux/amd64")`.
- Kiểm tra tương thích Go 1.20: `GOTOOLCHAIN=go1.20.14 go build`.

### 1.3. Chuẩn bị thư mục triển khai

Mọi dữ liệu được lưu **cạnh file thực thi**, không phụ thuộc thư mục hiện hành. Một bản triển khai trên Windows trông như sau:

```
go-print.exe
bin/            <- SumatraPDF, Ghostscript (chỉ cần trên Windows)
setting.json    <- tự tạo ở lần chạy đầu
logs/
downloads/
.tray.lock
```

Hãy đặt thư mục này ở nơi cố định, **không di chuyển sau khi cài service** (service ghi đường dẫn tới exe).

### 1.4. Chạy lần đầu

Mở `go-print` (nhấp đúp hoặc chạy từ terminal). Ứng dụng sẽ:

1. Tạo `setting.json` với giá trị mặc định nếu chưa có.
2. Hiện icon trên tray (chỉ cho phép một tray tại một thời điểm).
3. Nếu `run_as_service` bật, tự cài và khởi động service. Hệ điều hành sẽ hỏi quyền quản trị (UAC trên Windows, hộp thoại mật khẩu trên macOS, `pkexec` trên Linux).

Kiểm tra server đã chạy:

```bash
curl http://127.0.0.1:9101/ping
# OK
```

### 1.5. Điều khiển service bằng dòng lệnh

Chạy với quyền quản trị/root:

```bash
go-print install     # cài service
go-print start       # khởi động
go-print stop        # dừng
go-print uninstall   # gỡ service
```

Thông thường chỉ cần dùng menu tray, không cần các lệnh này.

---

## 2. Cấu hình

### 2.1. Trang cài đặt

Mở `http://127.0.0.1:9101/setting/` trên trình duyệt (hoặc truy cập `/`, sẽ tự chuyển hướng). Cấu hình được lưu vào `setting.json`.

### 2.2. Các tùy chọn trong `setting.json`

| Khóa | Mặc định | Ý nghĩa |
|---|---|---|
| `host` | `127.0.0.1` | Địa chỉ bind: `127.0.0.1`, `localhost` hoặc `0.0.0.0` |
| `port` | `9101` | Cổng lắng nghe (1–65535) |
| `run_as_service` | `true` | Tự cài/chạy service cùng hệ điều hành |
| `auto_update` | `true` | Dự phòng, tính năng tự cập nhật **chưa được cài đặt** |
| `log_retention_days` | `30` | Số ngày giữ log và file tải về; `0` = giữ vĩnh viễn |

Giá trị không hợp lệ sẽ tự được thay bằng mặc định. Nếu file bị lỗi cú pháp, ứng dụng chạy bằng mặc định và giữ nguyên file để bạn kiểm tra.

> **Bảo mật:** `0.0.0.0` cho phép mọi máy trong mạng gọi `/print`. Server không có xác thực và CORS đang mở (`*`), nên nên giữ `127.0.0.1` trừ khi thật sự cần.

---

## 3. Sử dụng API

Tất cả endpoint đều có CORS và ghi log request.

| Endpoint | Method | Mô tả |
|---|---|---|
| `/ping` | GET | Kiểm tra sống, trả `OK` |
| `/pc-info` | GET | Thông tin máy: hostname, OS, danh sách máy in |
| `/printer-info` | GET | Chi tiết trạng thái từng máy in |
| `/print` | **POST** | Tải file và in |
| `/setting/` | GET | Trang cài đặt (HTML) |
| `/setting/update` | **POST** | Cập nhật cài đặt |

### 3.1. Lấy danh sách máy in

```bash
curl http://127.0.0.1:9101/pc-info
curl http://127.0.0.1:9101/printer-info
```

Server dùng đúng tên máy in trả về ở đây khi tạo `print_command`.

### 3.2. In file

`/print` nhận tham số từ query string, form hoặc JSON body (JSON ghi đè query).

```bash
curl -X POST http://127.0.0.1:9101/print \
  -H "Content-Type: application/json" \
  -d '{
    "file_url": "https://example.com/invoice.pdf",
    "print_command": "lp -d \"HP_LaserJet\" -n 2 {file}",
    "expires": 1798000000,
    "signature": "<chữ ký do server tạo>",
    "delete_after_print": true,
    "callback_url": "https://example.com/print-result"
  }'
```

Từ JavaScript:

```js
await fetch('http://127.0.0.1:9101/print', {
  method: 'POST',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({
    file_url: 'https://example.com/invoice.pdf',
    print_command, // server tạo
    expires,
    signature,
  }),
});
```

#### Tham số chung

| Tham số | Mô tả |
|---|---|
| `file_url` | **Bắt buộc.** URL file cần in (tối đa 200 MiB, timeout tải 180 giây) |
| `delete_after_print` | `true` để xóa file sau khi in (kể cả khi in lỗi) |
| `callback_url` | URL nhận kết quả (POST JSON) sau khi in |
| `print_command` | **Bắt buộc.** Lệnh in do server tạo. `{file}` được thay bằng đường dẫn file đã tải (đã có dấu ngoặc kép); không có `{file}` thì file được nối vào cuối |
| `expires`, `signature` | **Bắt buộc.** Xem bên dưới |
| `overwrite` | `true` để ghi đè file trùng tên |

Lệnh chạy trong thư mục của ứng dụng, nên trên Windows có thể viết `bin\SumatraPDF64.exe -print-to "Tên máy in" -silent {file}` hoặc `bin\gswin64c.exe ...`.

#### Ký request có `print_command`

Khóa ký là hostname của máy in (trường `pc_id` trong `/pc-info`) nối liền với ngày hôm nay (`yyyy-mm-dd`, theo giờ của máy in), ví dụ `PC-KHO-012026-12-22`.

```php
date_default_timezone_set('Asia/Tokyo'); // phải trùng múi giờ của máy in
$secretKey = $pcId . date('Y-m-d');
$expires = time() + 60; // Unix timestamp, hết hạn sau 60 giây
$signature = hash_hmac('sha256', $expires . "\n" . $fileUrl . "\n" . $printCommand, $secretKey);
```

**Lưu ý:** hostname và ngày đều không bí mật, nên ai truy cập được `/print` cũng tự tạo được chữ ký. Cơ chế này không xác thực người gọi.

Gửi `file_url`, `print_command`, `expires`, `signature` đúng như giá trị đã ký. Sai chữ ký hoặc hết hạn sẽ nhận HTTP 401. Trong thời hạn, cùng một request có thể được gửi lại.

#### Callback

Nếu có `callback_url`, go-print POST JSON gồm toàn bộ tham số gốc cộng thêm:

- `status`: `1` thành công, `0` thất bại
- `message`: nội dung kết quả hoặc lỗi
- `print_command`: lệnh đã chạy

### 3.3. Lưu ý quan trọng

- File được tải về `downloads/<yyyy>/<mm>/<dd>/`. Trùng tên sẽ thành `name(1).pdf`.
- Lệnh in bị hủy sau 5 phút.
- `print_command` được chạy qua shell (`cmd /C` hoặc `sh -c`). Chỉ cho phép nguồn tin cậy gọi `/print`.
- Tên file lấy từ phần đường dẫn của URL, bỏ query string.

---

## 4. Menu tray

Icon tray cho phép bật/tắt service và đồng bộ với `run_as_service`. Trạng thái service được kiểm tra qua `/ping`. Mọi thao tác điều khiển service đều cần nâng quyền (UAC / mật khẩu / `pkexec`).

---

## 5. Xử lý sự cố

| Triệu chứng | Cách xử lý |
|---|---|
| `/ping` không trả lời | Service chưa chạy: bật từ tray hoặc `go-print start`. Xem `logs/` |
| Cổng bị chiếm | Server tự quay về cổng trong cài đặt đã lưu; đổi `port` rồi khởi động lại service |
| `405 Method Not Allowed` | `/print` và `/setting/update` chỉ nhận POST |
| `Failed to download file` | Kiểm tra URL, kết nối mạng, kích thước < 200 MiB |
| In lỗi / không ra giấy | Xem thông báo trong response và `logs/`; kiểm tra tên máy in từ `/pc-info` |
| Tray không mở | Có thể đã có tray khác đang chạy (`.tray.lock`) |
| Trình duyệt chặn gọi từ HTTPS | Dùng `127.0.0.1` (được coi là bối cảnh an toàn); server đã gửi header Private Network Access |

## 6. Phát triển

```bash
go install github.com/air-verse/air@latest
air        # live reload, artifact nằm trong tmp/
```

Dự án chưa có test hoặc cấu hình lint.
