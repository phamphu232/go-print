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

Dùng đúng tên máy in trả về ở đây làm `printer_id`.

### 3.2. In file

`/print` chỉ nhận JSON body (`Content-Type: application/json`). Bên gọi không gửi lệnh in: go-print tự dựng lệnh và chạy trực tiếp, không qua shell.

```js
await fetch('http://127.0.0.1:9101/print', {
  method: 'POST',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({
    printer_id: 'HP_LaserJet',
    print_engine: 3,
    file_url: 'https://example.com/invoice.pdf',
    print_options: { noscale: true },
  }),
});
```

| Tham số | Mô tả |
|---|---|
| `printer_id` | **Bắt buộc.** Tên máy in, phải có trong `/printer-info` |
| `print_engine` | Số, không bắt buộc. `1` Ghostscript (Windows, mặc định), `2` SumatraPDF (Windows), `3` CUPS `lp` (Linux, macOS, mặc định) |
| `file_url` | **Bắt buộc.** URL http/https của file PDF (tối đa 200 MiB, timeout tải 180 giây) |
| `print_options` | Tuỳ chọn in, xem bảng bên dưới |
| `job_id` | Số, tuỳ chọn. Dùng để đối chiếu log, callback và chặn in trùng (xem dưới bảng) |
| `delete_after_print` | `true` để xóa file sau khi in (kể cả khi in lỗi) |
| `callback_url` | URL nhận kết quả (POST JSON gồm `job_id`, `printer_id`, `print_engine`, `file_url`, `status`, `message`) |

**Chặn in trùng:** request có cùng `job_id` và cùng `Origin` với một job đang in, hoặc đã in thành công chưa quá 1 phút, sẽ nhận 409, không in và không gọi callback. Job bị lỗi thì gửi lại được ngay. Không gửi `job_id` (hoặc `0`) thì luôn in. Danh sách lưu trong bộ nhớ, restart service là mất.

#### `print_options`

| Option | Giá trị | CUPS | SumatraPDF | Ghostscript |
|---|---|---|---|---|
| `noscale` | `true` / `false` | ✓ | ✓ | bỏ qua |
| `scale` | `shrink`, `fit` (ghi đè `noscale`) | ✓ | ✓ | bỏ qua |
| `page_list` | `"1-3,5"` | ✓ | ✓ | ✓ |
| `dpi` | 72 đến 2400. Không gửi: Ghostscript 300, CUPS theo máy in | ✓ | bỏ qua | ✓ |
| `page_set` | `odd`, `even` | ✓ | ✓ | ✓ (bỏ qua nếu có `page_list`) |
| `copies` | 1 đến 100 | ✓ | ✓ | ✓ |
| `collate` | `true` / `false` | ✓ | bỏ qua | bỏ qua |
| `duplex` | `none`, `long`, `short` | ✓ | ✓ | bỏ qua |
| `color` | `color`, `monochrome` | ✓ | ✓ | bỏ qua |
| `paper` | `"A4"`, `"76mm x 130mm"`, `"auto"` | ✓ (trừ `auto`) | ✓ | bỏ qua |
| `tray` | tên hoặc số khay | ✓ | ✓ | bỏ qua |
| `center` | `true` | bỏ qua | ✓ | bỏ qua |
| `disable_auto_rotation` | `true` | bỏ qua | ✓ | bỏ qua |
| `keep_page_size` | `true` | bỏ qua | bỏ qua | ✓ |
| `orientation` | `portrait`, `landscape` | bỏ qua | bỏ qua | ✓ |

Tham số (hoặc giá trị như `paper: "auto"` với CUPS) mà engine không hỗ trợ sẽ được bỏ qua. Giá trị không hợp lệ (sai định dạng, ngoài khoảng cho phép) vẫn trả 400.

SumatraPDF đi kèm là bản 3.6. In một phần trang chỉ có trên giao diện của SumatraPDF, không gọi được từ dòng lệnh.

Kết quả trả về là JSON `{"status": 1|0, "message": "..."}`:

| HTTP | Ý nghĩa |
|---|---|
| 200 | Lệnh in chạy thành công (CUPS: đã vào hàng đợi) |
| 400 | Thiếu tham số, máy in không tồn tại, `print_engine` không hợp hệ điều hành, giá trị option không hợp lệ |
| 403 | Origin không nằm trong `allowed_origins` |
| 409 | Trùng `job_id` |
| 415 | `Content-Type` không phải JSON |
| 500 | Lệnh in lỗi |
| 502 | Không tải được file hoặc file không phải PDF |
| 504 | Lệnh in quá 5 phút |

> **Bảo mật:** server không xác thực người gọi. Đặt `allowed_origins` là địa chỉ web của bạn, nếu để trống thì trang web bất kỳ mở trên máy này đều gửi lệnh in được.

### 3.3. Lưu ý

- File được tải về `downloads/<yyyy>/<mm>/<dd>/`. Nếu trùng tên, file cũ được đổi thành `name-del-<ngàythángnămgiờphútgiây>.pdf`, file mới giữ tên `name.pdf`. Khi file cũ đang được job khác dùng, file mới sẽ là `name(1).pdf`.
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
| `Failed to download file` (502) | Kiểm tra URL, kết nối mạng, kích thước < 200 MiB |
| In lỗi / không ra giấy | Xem thông báo trong response và `logs/`; kiểm tra tên máy in từ `/pc-info` |
| Tray không mở | Có thể đã có tray khác đang chạy (`.tray.lock`) |
| Trình duyệt chặn gọi từ HTTPS | Dùng `127.0.0.1` (được coi là bối cảnh an toàn); server đã gửi header Private Network Access |

## 6. Phát triển

```bash
go install github.com/air-verse/air@latest
air        # live reload, artifact nằm trong tmp/
```

Chạy test bằng `go test ./...`. Dự án chưa có cấu hình lint.
