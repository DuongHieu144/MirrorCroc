package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

func newHelpTab(openSend, openReceive func()) fyne.CanvasObject {
	text := func(markdown string) *widget.RichText {
		content := widget.NewRichTextFromMarkdown(markdown)
		content.Wrapping = fyne.TextWrapWord
		return content
	}

	header := container.NewVBox(
		text("## Hướng dẫn sử dụng MirrorCroc\nĐồng bộ một chiều từ thư mục máy gửi sang thư mục máy nhận. Bấm vào từng mục bên dưới để xem chi tiết."),
		container.NewHBox(
			widget.NewButton("Mở tab Gửi", openSend),
			widget.NewButton("Mở tab Nhận", openReceive),
		),
		text("**Chọn thư mục nhận riêng cho dữ liệu đồng bộ.** Khi tắt Dry-run, file không còn ở nguồn sẽ bị xóa ở đích. Dry-run vẫn ghi và cập nhật file; chỉ bỏ qua việc xóa file thừa."),
	)

	topics := []struct {
		title string
		body  string
	}{
		{
			title: "1. Bắt đầu: kết nối hai đầu",
			body: `1. Trên cả hai máy, vào tab **Gửi**, chọn cùng relay rồi bấm **Lưu relay**. Nếu dùng relay riêng, nhập cùng địa chỉ và mật khẩu.
2. Trên máy gửi, bấm **Copy** để lấy NodeKey.
3. Trên máy nhận, vào tab **Nhận → Thêm**. Nhập tên để dễ nhận biết máy gửi, dán NodeKey vừa sao chép, chọn thư mục nhận và **Dùng relay chung** rồi bấm **Lưu**. Có thể chọn relay riêng cho peer nếu cần.
4. Bật công tắc **Nhận** trên dòng vừa thêm. Giữ **Dry-run** bật trong lần thử đầu.
5. Trên máy gửi, chọn thư mục nguồn rồi bấm **Đồng bộ ngay**. Theo dõi khung **Nhật ký** ở hai đầu để kiểm tra kết quả.

NodeKey phải khớp ở hai đầu. Mật khẩu relay là thông tin riêng, khác với NodeKey. Chỉ chia sẻ NodeKey với người bạn muốn đồng bộ dữ liệu.`,
		},
		{
			title: "2. Gửi thủ công và tự động",
			body: `- **Chọn thư mục:** chọn thư mục nguồn chứa dữ liệu cần gửi.
- **Đồng bộ ngay:** gửi file mới, file thay đổi và thông tin các file đã xóa. Nếu chưa có thay đổi, app báo “không có gì để gửi”.
- **Gửi lại toàn bộ:** gửi lại tất cả file hiện có trong thư mục nguồn.
- **Tự động theo dõi:** gửi khi thư mục nguồn có thay đổi và đã ổn định. Giữ app mở để tiếp tục theo dõi.
- **Hủy lần gửi:** dừng lần truyền đang chạy; chế độ tự động vẫn có thể gửi ở lần thay đổi tiếp theo.

**Nhập key** dùng NodeKey đã có. **Đổi mã mới** tạo NodeKey khác; cần cập nhật NodeKey tương ứng ở máy nhận trước khi gửi tiếp.`,
		},
		{
			title: "3. Nhận dữ liệu và quản lý máy gửi",
			body: `Mỗi dòng trong tab **Nhận** là một cấu hình máy gửi (peer), gồm tên, NodeKey, thư mục đích và lựa chọn relay.

- **Thêm:** tạo một cấu hình nhận mới.
- **Nhận:** bật hoặc tắt nhận riêng cho từng dòng. Bật nhận trước khi máy gửi bắt đầu truyền.
- **Sửa:** tắt nhận, chọn dòng cần sửa rồi cập nhật tên, NodeKey, thư mục đích hoặc relay.
- **Xóa:** xóa cấu hình đã chọn; dữ liệu trong thư mục nhận vẫn được giữ lại.

Mỗi cấu hình phải có NodeKey riêng. Các thư mục nhận không được trùng nhau hoặc nằm bên trong nhau.`,
		},
		{
			title: "4. Dry-run và việc xóa file",
			body: `**Dry-run bật mặc định:** file gửi đến vẫn được ghi hoặc cập nhật. File thừa ở thư mục nhận được giữ lại; Nhật ký hiển thị các file dự kiến xóa.

**Khi tắt Dry-run:** app sẽ xóa file ở thư mục nhận nếu file đó không còn trong danh sách của máy gửi, kể cả file bạn tự thêm vào thư mục đích.

Để đổi chế độ cho một cấu hình đang nhận, tắt công tắc **Nhận**, thay đổi Dry-run rồi bật nhận lại. Hãy thử bằng thư mục mẫu trước khi áp dụng cho dữ liệu cần giữ.`,
		},
		{
			title: "5. Cấu hình relay",
			body: `Relay giúp hai đầu kết nối và truyền dữ liệu. Cả máy gửi và máy nhận đều cần truy cập được relay.

1. Trên máy gửi, vào phần **Relay** trong tab **Gửi**. Chọn **Relay công cộng**, hoặc **Relay tùy chỉnh** và nhập địa chỉ dạng **host:port**, ví dụ relay.example.com:9009. Nhập mật khẩu nếu có rồi bấm **Lưu relay**.
2. Trên máy nhận, khi thêm hoặc sửa peer, chọn một trong ba cách dùng relay:

- **Dùng relay chung:** lấy địa chỉ và mật khẩu từ phần Relay của tab Gửi trên máy nhận. Cấu hình chung này phải khớp với máy gửi tương ứng.
- **Relay công cộng:** dùng relay công cộng riêng cho peer, thay cho cấu hình chung.
- **Relay tùy chỉnh:** nhập địa chỉ và mật khẩu riêng cho peer. Đặt máy gửi dùng cùng thông tin này.

3. Bấm **Lưu** trong form peer và kiểm tra relay hiển thị ở dòng peer.
4. Một receiver đang chạy giữ cấu hình lúc được bật. Sau khi đổi relay, tắt rồi bật lại công tắc **Nhận** để áp dụng. Cần tắt nhận trước khi sửa peer.

Địa chỉ và mật khẩu relay phải giống nhau ở hai đầu. Việc lưu relay chưa có nghĩa là đã kết nối thành công; xem Nhật ký khi gửi hoặc nhận để kiểm tra.`,
		},
		{
			title: "6. Thử gửi và nhận trên cùng máy",
			body: `Có thể kiểm thử bằng một máy và cùng một app.

1. Tạo hai thư mục mẫu tách biệt, không lồng nhau: một thư mục gửi và một thư mục nhận.
2. Thêm vài file mẫu vào thư mục gửi.
3. Trong tab Nhận, thêm cấu hình dùng chính NodeKey ở tab Gửi, chọn thư mục nhận mẫu và **Dùng relay chung**, rồi bật Nhận.
4. Trong tab Gửi, chọn thư mục gửi mẫu rồi bấm Đồng bộ ngay.
5. So sánh file ở hai thư mục. Thử thêm, sửa file và gửi lại. Muốn kiểm tra việc xóa, tắt Nhận, bỏ chọn Dry-run rồi bật Nhận lại trước lần gửi tiếp theo.

Không chọn cùng một thư mục cho cả hai đầu. Khi dùng hai máy, thực hiện các bước tương ứng trên từng máy.`,
		},
		{
			title: "7. Khi chưa gửi hoặc nhận được",
			body: `- **Chờ lâu, chưa có file:** kiểm tra máy nhận đã bật Nhận, NodeKey khớp và cả hai đầu dùng cùng relay.
- **bad password:** mật khẩu bị relay từ chối. Kiểm tra mật khẩu trên cả hai app và cấu hình relay server.
- **Timeout hoặc không kết nối được:** kiểm tra mạng, địa chỉ relay, dịch vụ relay và firewall. Relay croc mặc định dùng các cổng TCP 9009–9013.
- **không có gì để gửi:** thư mục nguồn không có thay đổi cần gửi. Có thể dùng Gửi lại toàn bộ nếu muốn gửi lại tất cả file.

Khung **Nhật ký** chứa thông báo từ cả bên gửi và bên nhận. Kiểm tra nội dung lỗi tại đây trước khi thử lại.`,
		},
	}

	items := make([]*widget.AccordionItem, 0, len(topics))
	for _, topic := range topics {
		items = append(items, widget.NewAccordionItem(topic.title, text(topic.body)))
	}
	sections := widget.NewAccordion(items...)
	sections.MultiOpen = true
	sections.Open(0)
	return container.NewPadded(container.NewBorder(header, nil, nil, nil, container.NewVScroll(sections)))
}
