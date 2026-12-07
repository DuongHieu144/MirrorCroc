# Hướng dẫn sử dụng MirrorCroc

MirrorCroc đồng bộ một chiều: thư mục nguồn ở máy gửi được mirror sang thư mục
đích ở máy nhận. Đây không phải công cụ sao lưu. Khi tắt Dry-run, các file ở
đích không có trong trạng thái nguồn có thể bị xóa.

## 1. Chuẩn bị hai máy

1. Chạy MirrorCroc trên cả máy gửi và máy nhận.
2. Đảm bảo ứng dụng có `croc.exe` (Windows) hoặc `croc` (Linux/macOS) cạnh file
   MirrorCroc; nếu không, croc cần có trong `PATH`.
3. Chọn relay. Relay công cộng là mặc định. Nếu dùng relay riêng, relay cần
   hoạt động và các cổng TCP của nó phải truy cập được từ cả hai máy.
4. Chỉ dùng NodeKey và mật khẩu relay với máy chủ/peer mà bạn tin cậy.

## 2. Thiết lập máy gửi

1. Mở tab **Gửi**. Ứng dụng tạo NodeKey và lưu tự động khi chạy lần đầu.
2. Chọn **Copy** để lấy NodeKey; gửi NodeKey cho máy nhận qua kênh riêng tư.
   Không dùng chung NodeKey giữa những máy gửi khác nhau.
3. Trong thẻ **Thư mục gửi**, chọn thư mục nguồn.
4. Trong thẻ **Relay**, chọn relay công cộng hoặc relay tùy chỉnh:
   - Relay tùy chỉnh nhập theo dạng `host:port`, ví dụ
     `relay.example.com:9009`.
   - Nếu relay yêu cầu mật khẩu, nhập mật khẩu ở ô riêng.
   - Bấm **Lưu relay**.

## 3. Thiết lập máy nhận

1. Mở tab **Nhận**, bấm **Thêm**.
2. Nhập tên peer và NodeKey đã lấy từ máy gửi.
3. Chọn thư mục nhận. MirrorCroc chỉ áp dụng đồng bộ bên trong thư mục này.
4. Chọn relay cho peer:
   - **Dùng relay chung**: dùng địa chỉ và mật khẩu đang cấu hình ở thẻ Relay
     của tab Gửi trên máy nhận.
   - **Relay công cộng**: ghi đè relay chung bằng relay công cộng.
   - **Relay tùy chỉnh**: nhập relay và mật khẩu riêng cho peer này.
5. Bấm **Lưu**. Chọn peer trong danh sách rồi bật công tắc **Nhận**.

Peer cũ chưa có cấu hình relay riêng sẽ tiếp tục dùng relay chung. Danh sách
hiển thị relay được cấu hình cho từng peer. Nếu sửa peer, trước tiên hãy tắt
receiver của peer đó.

## 4. Đảm bảo hai đầu khớp relay

Máy gửi và peer nhận tương ứng phải dùng cùng địa chỉ relay và cùng mật khẩu:

- Nếu peer nhận chọn **Dùng relay chung**, cấu hình relay chung ở máy nhận
  phải trùng cấu hình trong tab Gửi trên máy gửi.
- Nếu peer nhận chọn **Relay công cộng** hoặc **Relay tùy chỉnh**, hãy đặt máy
  gửi dùng đúng relay đó trong thẻ **Relay**.
- Nếu relay có mật khẩu, nhập cùng mật khẩu ở hai đầu. Mật khẩu relay khác với
  NodeKey.

Một peer đang chạy giữ kết nối/cấu hình lúc được bật. Sau khi đổi relay hoặc
thông tin peer, hãy tắt rồi bật lại receiver để áp dụng. Một lần gửi chỉ dùng
relay đang cấu hình ở máy gửi; nếu các peer cần relay khác nhau, đổi relay
máy gửi cho khớp peer cần đồng bộ.

## 5. Gửi và nhận dữ liệu

1. Bật receiver ở máy nhận trước.
2. Ở máy gửi, chọn một trong các cách:
   - **Đồng bộ ngay**: gửi các file mới hoặc thay đổi.
   - **Gửi lại toàn bộ**: gửi lại toàn bộ file hiện có; dùng khi receiver mới
     hoặc cần đồng bộ lại toàn bộ dữ liệu.
   - **Tự động theo dõi**: theo dõi thay đổi trong thư mục và gửi sau khi file
     ổn định; ứng dụng bỏ qua một số file tạm phổ biến.
3. Theo dõi trạng thái và Nhật ký ở dưới cửa sổ. Có thể bấm **Hủy lần gửi**
   khi cần dừng lần gửi hiện tại.
4. Giữ receiver bật để nhận các lần gửi tiếp theo. Tắt công tắc **Nhận** khi
   muốn ngừng chờ nhận từ peer đó.

## 6. Dry-run và xóa file thừa

Dry-run được bật mặc định trên máy nhận:

- File nhận được vẫn được ghi/cập nhật vào thư mục đích.
- File thừa ở thư mục đích **không bị xóa**.

Chỉ bỏ chọn Dry-run nếu muốn mirror đầy đủ, bao gồm xóa file thừa không còn
trong manifest từ máy gửi. Lựa chọn Dry-run áp dụng khi receiver được bật; nếu
đổi lựa chọn trong lúc receiver đang chạy, hãy tắt/bật receiver để áp dụng.
Trước lần chạy đầu tiên không dùng Dry-run, hãy sao lưu dữ liệu quan trọng ở
thư mục đích.

## 7. Sửa hoặc xóa peer

- Chọn peer rồi bấm **Sửa** để đổi tên, NodeKey, thư mục nhận hoặc relay.
- Receiver phải được tắt trước khi sửa peer.
- Chọn peer rồi bấm **Xóa** để xóa cấu hình peer. Thao tác này không xóa dữ liệu
  trong thư mục nhận.
- Không đặt thư mục nhận trùng hoặc nằm bên trong thư mục nhận của peer khác.

## 8. Đổi NodeKey

**Đổi mã mới** tạo NodeKey mới cho máy gửi. Sau khi đổi, cập nhật NodeKey tương
ứng ở peer trên máy nhận. NodeKey khác sẽ có state đồng bộ riêng; nếu cần đưa
peer về trạng thái đầy đủ, chọn **Gửi lại toàn bộ**.

## 9. Cấu hình và lưu ý bảo mật

- Cài đặt chung như NodeKey, thư mục gửi và relay nằm trong `gui.json`.
- Peer nhận và relay riêng của peer nằm trong `peers.json`.
- Trên Windows, thư mục cấu hình thường là `%AppData%\mirrorcroc`; trên
  Linux thường là `~/.config/mirrorcroc`.
- Mật khẩu relay được lưu trong file cấu hình người dùng. Không chia sẻ các
  file cấu hình này nếu không muốn lộ thông tin kết nối.
- Manifest được truyền bên trong gói để xác minh, không xuất hiện như file dữ
  liệu trong thư mục nhận.
- Không chọn thư mục gốc hoặc thư mục chứa dữ liệu không liên quan làm nơi
  nhận nếu bạn định tắt Dry-run.

## 10. Xử lý sự cố nhanh

- **Không nhận được dữ liệu**: bật receiver trước khi gửi; kiểm tra NodeKey,
  địa chỉ relay và mật khẩu ở hai đầu.
- **Đổi relay nhưng receiver vẫn kết nối như cũ**: tắt rồi bật receiver.
- **Chỉ cổng 9009 kiểm tra được**: relay croc mặc định có thể cần thêm các
  cổng TCP khác. Kiểm tra cấu hình cổng của relay và firewall VPS/nhà cung cấp.
- **Receiver báo cần gửi toàn bộ**: bấm **Gửi lại toàn bộ** ở máy gửi.
- **Có lỗi**: đọc toàn bộ Nhật ký ở cả hai máy; không gửi NodeKey hoặc mật khẩu
  relay công khai khi nhờ hỗ trợ.
