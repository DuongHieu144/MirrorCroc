# MirrorCroc

MirrorCroc là ứng dụng Go đồng bộ **một chiều** một thư mục từ máy gửi sang
máy nhận. Ứng dụng đóng gói các file cần truyền cùng manifest rồi dùng croc
để truyền qua relay.

> Đây là mirror, không phải backup: ở máy nhận, file không còn trong manifest
> của máy gửi sẽ bị xóa. Chỉ nhận dữ liệu từ NodeKey mà bạn tin cậy.

Xem [Hướng dẫn sử dụng](./HUONG_DAN_SU_DUNG.md) để thiết lập máy gửi/nhận,
relay chung hoặc riêng theo peer và các chế độ đồng bộ.

## Tính năng

- Giao diện desktop Fyne với tab **Gửi**, **Nhận** và **Hướng dẫn**.
- Hướng dẫn ngay trong app về thiết lập hai đầu, relay, Dry-run và xử lý lỗi thường gặp.
- Gửi thủ công, gửi lại toàn bộ hoặc theo dõi thư mục tự động.
- Có thể hủy lần gửi đang chạy mà không tắt watcher.
- Quản lý nhiều peer nhận, mỗi peer có NodeKey và thư mục đích riêng.
- Chọn relay công cộng hoặc cấu hình relay riêng dạng `host:port`, có mật khẩu
  tùy chọn.
- Manifest lưu đường dẫn tương đối, size, mtime và SHA-256.
- ZIP chỉ chứa file mới/thay đổi, nhưng luôn kèm manifest đầy đủ.
- Chặn path traversal và symlink không an toàn khi giải nén; từ chối manifest rỗng.
- Dry-run ở máy nhận để xem các file sẽ bị xóa mà không xóa chúng.
- State và cấu hình được lưu trong thư mục cấu hình riêng của người dùng.

## Yêu cầu

- Go 1.23 trở lên để phát triển/build.
- Ứng dụng cần croc tương thích với hệ điều hành/kiến trúc. Transport tìm
  `croc.exe` hoặc `croc` cạnh app trước, sau đó mới tìm trên `PATH`.
- Build giao diện desktop Fyne cần compiler C tương thích với cgo và thư viện
  phát triển đồ họa của hệ điều hành. Windows cần MinGW-w64 64-bit; Linux cần
  các thư viện X11/OpenGL và compiler C. Nên build trực tiếp trên OS đích.

## Chạy giao diện

Từ thư mục dự án:

```powershell
go run ./cmd/app
```

Trên Linux/macOS, dùng lệnh tương tự từ terminal ở thư mục dự án:

```sh
go run ./cmd/app
```

### Tab Gửi

1. NodeKey được tạo và lưu tự động lần đầu chạy.
2. Nút **Copy** sao chép key; **Nhập key** dùng key đã có ở máy nhận;
   **Đổi mã mới** tạo key khác. Hai đầu phải dùng cùng NodeKey.
3. Chọn thư mục gửi.
4. Chọn **Đồng bộ ngay**, **Gửi lại toàn bộ**, hoặc bật **Tự động theo dõi**.
5. Tự động theo dõi debounce 3 giây, bỏ qua file tạm phổ biến và quét dự phòng
   định kỳ mỗi 60 giây.
6. Phần **Relay** cho phép chọn relay công cộng hoặc nhập relay riêng. Nếu VPS
   bật mật khẩu croc, nhập mật khẩu relay; hai đầu phải dùng cùng địa chỉ và
   mật khẩu. Địa chỉ được lưu trong `gui.json`; thay relay khi receiver đang
   chạy thì tắt/bật lại receiver để kết nối lại. Địa chỉ relay hiện tại cũng
   hiển thị trong cả hai tab.

### Tab Nhận

1. Chọn **Thêm**, nhập tên và NodeKey, rồi chọn thư mục nhận bằng hộp thoại.
   Chọn peer trong danh sách rồi bấm **Sửa** để cập nhật tên, NodeKey hoặc thư
   mục nhận; cần tắt receiver của peer trước khi sửa.
2. Mỗi peer mặc định dùng relay chung của tab Gửi; khi thêm hoặc sửa peer, có
   thể chọn relay công cộng hoặc nhập relay riêng và mật khẩu riêng. Máy gửi
   tương ứng phải dùng cùng relay. Bật công tắc **Nhận** riêng trên dòng peer
   muốn nhận; mỗi peer có thể bật hoặc dừng độc lập. Các NodeKey trùng nhau,
   relay sai định dạng và thư mục đích trùng/lồng nhau sẽ bị từ chối.
3. **Dry-run bật mặc định**. Khi bật, receiver không xóa file thừa; bỏ chọn
   dry-run nếu muốn áp dụng mirror với thao tác xóa. Lựa chọn này áp dụng cho
   receiver được khởi động sau đó.
4. Khung log ở dưới hiển thị sự kiện từ cả gửi và nhận.

Receiver chờ nhận liên tục. Khi nhận gói, ứng dụng xác minh manifest/hash, áp
dụng file rồi dọn file không có trong manifest tại thư mục đích. Manifest được
giữ trong gói để xác minh nhưng không chép thành file hiển thị trong thư mục
đích. Dry-run chỉ bỏ qua việc xóa file thừa; các file truyền đến vẫn được áp dụng.
Tên `manifest.json` ở ngay gốc thư mục nguồn được dành riêng cho metadata truyền
nên không được mirror như một file dữ liệu thông thường.

## Chạy CLI

CLI vẫn được giữ cho thao tác thủ công và kiểm thử:

```sh
go run ./cmd send-manual --dir <thư_mục_nguồn> --key <NodeKey>
go run ./cmd send-manual --dir <thư_mục_nguồn> --key <NodeKey> --full
go run ./cmd send-auto --dir <thư_mục_nguồn> --key <NodeKey>
go run ./cmd receive --dir <thư_mục_đích> --key <NodeKey>
go run ./cmd receive --dir <thư_mục_đích> --key <NodeKey> --dry-run
```

Lệnh `diff`, `test-pack`, `test-apply`, `test-send` và `test-recv` là các tiện
ích CLI đời đầu. `diff` đọc/ghi `manifest.json` ở thư mục làm việc hiện tại;
file này không phải state mà GUI sử dụng.

## Build và đóng gói

Build GUI trên chính hệ điều hành đích:

```sh
go build -trimpath -ldflags="-s -w" -o dist/MirrorCroc ./cmd/app
```

Sau đó đặt binary croc đúng nền tảng cạnh ứng dụng:

- Windows: `MirrorCroc.exe` và `croc.exe`.
- Linux/macOS: `MirrorCroc` và `croc`; cấp quyền thực thi cho cả hai.

Nén cả app và croc để phát hành. Windows PowerShell:

```powershell
Compress-Archive -Path .\dist\MirrorCroc.exe, .\dist\croc.exe `
  -DestinationPath .\dist\MirrorCroc-windows-amd64.zip -Force
```

Linux:

```sh
chmod +x dist/MirrorCroc dist/croc
tar -czf dist/MirrorCroc-linux-amd64.tar.gz -C dist MirrorCroc croc
```

Mỗi OS và kiến trúc cần binary riêng. Bản kiểm tra với `-tags ci` dùng driver
Fyne trong bộ nhớ, không phải app desktop để phát hành.

## Cấu hình và state

Các file nằm dưới thư mục cấu hình người dùng trong thư mục `mirrorcroc`:

- `gui.json`: NodeKey, thư mục gửi, relay và mật khẩu relay tùy chọn (được lưu
  trong thư mục cấu hình người dùng; chỉ nhập mật khẩu của relay bạn tin cậy).
- `peers.json`: danh sách peer nhận.
- `<hash-NodeKey>/send/state.json`: manifest/state phía gửi.
- `<hash-NodeKey>/receive/state.json`: state phía nhận.

Ví dụ trên Windows, thư mục gốc thường là `%AppData%\mirrorcroc`; trên Linux
thường là `~/.config/mirrorcroc`. Vị trí chính xác do `os.UserConfigDir()` của
hệ điều hành quyết định.

## Cấu trúc mã nguồn

```text
cmd/
  main.go              CLI và parse tham số
  legacy.go            Các lệnh CLI đời đầu
  app/
    main.go            Điểm vào và giao diện Fyne
    settings.go        Tạo/đọc/lưu cấu hình GUI
    peers.go           Đọc/lưu và kiểm tra peers.json
    receive.go         Giao diện và lifecycle các receiver
internal/
  engine/              Điều phối gửi/nhận, state và events
  manifest/            Quét file, hash và so sánh manifest
  pack/                Đóng gói ZIP và giải nén an toàn
  receiver/            Áp dụng manifest và dọn file thừa
  transport/           Interface transport và wrapper croc
  watcher/             Theo dõi thư mục cho chế độ gửi tự động
```

Các file `*_test.go` kiểm thử package tương ứng.

## Kiểm tra

```sh
go test ./...
go vet ./...
```

Trên môi trường không có toolchain native cho Fyne, có thể kiểm tra bằng:

```sh
go test -tags ci ./...
go vet -tags ci ./...
```

Các lệnh `-tags ci` không thay thế build native cho desktop.
