# Hướng dẫn hiểu và thuyết trình CrocCoc

Tài liệu này giúp người trình bày nắm kiến trúc CrocCoc ở mức đủ để giải thích và trả lời câu hỏi. Chi tiết kỹ thuật chính thức nằm trong [kiến trúc](architecture.md), [mô hình đe dọa](threat-model.md) và [hợp đồng truyền](transfer-contract.md). Tài liệu này mô tả phiên bản 0.3.0.

## 1. CrocCoc là gì, trong một câu

CrocCoc là ứng dụng Windows có giao diện đồ họa để gửi tệp giữa hai máy bằng một mã kết nối. Nó bọc quanh công cụ nguồn mở Croc (đã ghim phiên bản 11.6.4) và thêm lớp an toàn khi nhận tệp.

Ba ý nên nhấn mạnh khi trình bày:

1. Người dùng không cần dòng lệnh. Gửi là chọn tệp rồi gửi mã. Nhận là dán mã rồi xác nhận.
2. Dữ liệu được mã hóa đầu cuối theo giao thức Croc. Relay chỉ chuyển tiếp dữ liệu đã mã hóa.
3. Bên nhận luôn được hỏi trước. Tệp không bao giờ ghi đè tệp đã có.

## 2. Bức tranh kiến trúc

```
+--------------------------------------------------------------+
| Giao diện (React + TypeScript, chạy trong WebView2)          |
|  - màn hình Gửi / Nhận / Cài đặt, tiến độ, lịch sử, QR       |
|  - adapter kiểm tra dữ liệu từ host trước khi dùng           |
+------------------------------+-------------------------------+
                               | Wails bridge (gọi hàm + sự kiện)
+------------------------------v-------------------------------+
| Host (Go, Wails v2)  app.go, main.go                         |
|  - cửa sổ, khay hệ thống, thông báo, menu Explorer           |
|  - chỉ cho chạy một bản (SingleInstanceLock)                 |
+------------------------------+-------------------------------+
                               |
+------------------------------v-------------------------------+
| Backend (Go, backend/transfer)                               |
|  - một coordinator giữ trạng thái và quyết định hủy          |
|  - kiểm tra nguồn gửi, thư mục nhận, staging, publish        |
+------------------------------+-------------------------------+
                               | pipe riêng, khung dữ liệu có kiểu
+------------------------------v-------------------------------+
| Worker (croccoc-engine.exe = Croc 11.6.4 + bản vá nhỏ)       |
|  - nói giao thức Croc với relay và máy bên kia               |
|  - được kiểm SHA-256 trước khi chạy                          |
+--------------------------------------------------------------+
```

Vì sao tách worker thành tiến trình riêng: Croc nguyên bản hỏi nhận tệp bằng dòng nhắc trên bàn phím và không cho biết trước danh sách tệp ở dạng máy đọc được. CrocCoc cần danh sách đó để hiện hộp xác nhận. Bản vá nhỏ cho worker đưa danh sách, quyết định nhận và kết quả qua một pipe có cấu trúc. Mã kết nối và mật khẩu relay đi qua pipe, không đi qua tham số dòng lệnh hay biến môi trường.

## 3. Luồng gửi và nhận

**Gửi**

1. Người dùng chọn tệp hoặc thư mục (nút chọn, kéo thả, hoặc menu chuột phải Explorer).
2. Backend kiểm từng nguồn và giữ khóa để tệp không bị đổi giữa chừng.
3. Worker tạo mã kết nối. Giao diện hiện mã, nút sao chép, chia sẻ và mã QR.
4. Bên nhận kết nối, bên gửi đẩy dữ liệu. Giao diện hiện tiến độ, tốc độ và thời gian còn lại.

**Nhận**

1. Người dùng dán mã và chọn thư mục đích.
2. Worker nhận danh sách tệp trước, chưa nhận dữ liệu.
3. Giao diện hiện danh sách. Người dùng chọn mục muốn nhận hoặc từ chối. Không trả lời thì hết thời hạn và không ghi gì.
4. Sau khi đồng ý, dữ liệu vào một thư mục tạm ngẫu nhiên nằm ngay trong thư mục đích (staging).
5. Khi nhận đủ và kiểm tra xong, từng mục được đổi tên vào chỗ cuối cùng bằng thao tác không ghi đè. Nếu tên đã có, thao tác thất bại thay vì thay tệp cũ.

## 4. Các nguyên tắc an toàn (phần hay bị hỏi)

| Nguyên tắc | Cách làm |
| --- | --- |
| Hỏi trước khi nhận | Danh sách tệp hiện ra và chờ đồng ý. Từ chối hoặc hết hạn thì không ghi dữ liệu. |
| Không ghi đè | Publish bằng đổi tên không thay thế. Trùng tên thì báo, không tự đổi tên (tự đổi tên là việc của bản 0.4.0, và sẽ hiện trước cho người dùng). |
| Tên tệp độc hại | Chặn đường tuyệt đối, `..`, tên thiết bị Windows như CON hoặc NUL, luồng dữ liệu ẩn (ADS), liên kết và reparse point. |
| Giới hạn | Tối đa 10.000 mục và 20 GiB mỗi phiên; kiểm dung lượng trống trước khi nhận. |
| Bí mật không rò | Mã và mật khẩu relay không vào argv, log hay lịch sử. Mật khẩu relay riêng lưu bằng Windows Credential Manager. |
| Worker tin cậy | Hash SHA-256 của worker được ghim trong mã; sai hash thì không chạy. |
| Phát hành | Gói có SBOM, bảng hash và `trust.json` ký Ed25519. Chưa có chứng thư Authenticode, nên SmartScreen có thể cảnh báo. |

Câu trả lời ngắn khi bị hỏi "có an toàn không": mã hóa đầu cuối do Croc đảm nhiệm; CrocCoc thêm kiểm tra tên tệp, hỏi trước khi nhận và không bao giờ ghi đè. Người có mã kết nối vẫn có thể kết nối, nên mã chỉ nên chia sẻ qua kênh người dùng tin.

## 5. Có gì mới trong 0.3.0 và chúng hoạt động thế nào

| Tính năng | Cách hoạt động | Điểm cần nói rõ |
| --- | --- | --- |
| Tốc độ và thời gian còn lại | Giao diện lấy mẫu số byte đã truyền trong 8 giây gần nhất, tính tốc độ, rồi suy ra thời gian còn lại. Cần ít nhất 1 giây dữ liệu mới hiện. | Là ước tính ở giao diện; backend không đổi giao thức. |
| Lịch sử truyền | Lưu trong `localStorage`: mã phiên nội bộ, hướng, trạng thái, thời điểm. Tối đa 100 mục, có nút xóa. | Không lưu mã kết nối, tên tệp hay đường dẫn. Phiên đang chạy mà ứng dụng bị tắt sẽ hiện là bị gián đoạn. |
| Mã QR | Thư viện `qrcode-generator` (MIT) vẽ mã thành ảnh SVG ngay trong ứng dụng. Chỉ hiện khi bấm "Hiện mã QR". | Không gửi mã ra ngoài. Mã là bí mật nên mặc định ẩn. |
| Giao diện tiếng Anh | Tiếng Việt là ngôn ngữ gốc. Tiếng Anh tra theo câu tiếng Việt trong một từ điển; có kiểm thử bắt buộc mọi câu đều có bản dịch. | Thông báo lỗi từ backend Go vẫn là tiếng Việt. |
| Menu Explorer "Gửi bằng CrocCoc" | Trình cài đặt (tùy chọn) ghi khóa registry của người dùng hiện tại. Khi bấm, Windows chạy `CrocCoc.exe --send "<đường dẫn>"`. Nếu app đang chạy, bản mới chỉ chuyển đường dẫn sang bản đang chạy. | Đường dẫn chỉ vào danh sách xem trước. Người dùng vẫn phải bấm gửi và backend kiểm lại từng nguồn. Gỡ cài đặt xóa mục menu. |
| Chạy nền trong khay | Tùy chọn trong Cài đặt, mặc định tắt. Bật thì đóng cửa sổ chỉ ẩn nó; biểu tượng khay có menu Mở và Thoát. | Nếu không tạo được biểu tượng khay thì đóng cửa sổ vẫn thoát như cũ, để cửa sổ không bao giờ bị "mất". |
| QA trên `main` và pull request | Workflow Windows QA chạy khi có push vào `main` và khi mở pull request. | Giúp lỗi bị bắt trước khi gộp. |

## 6. Cách phát hành

1. Mã nguồn nằm trên GitHub; mọi thay đổi vào `main` qua pull request có Windows QA.
2. Workflow `release-candidate` chạy bằng tay, cần người duyệt ở môi trường `release-signing`.
3. Workflow build gói ZIP và trình cài đặt, ký `trust.json`, chạy kiểm thử cài đặt, rồi tạo GitHub Release.
4. Trang web croccoc.vercel.app đọc danh sách release từ GitHub và tự hiện bản mới nhất nếu đủ bốn tệp: trình cài đặt, ZIP, bảng hash và `trust.json`.
5. Ứng dụng tự kiểm tra bản mới và hiển thị; việc tự cài đặt cập nhật hiện vẫn bị khóa cho tới khi đủ nghiệm thu.

## 7. Giới hạn nên nói thẳng

- Chỉ hỗ trợ Windows 10/11 x64. Linux và macOS chưa làm.
- Chưa có chữ ký Authenticode.
- Các tính năng 0.3.0 mới được kiểm bằng kiểm thử tự động và kiểm thủ công trên giao diện mô phỏng; chưa có nghiệm thu đầy đủ trên nhiều máy Windows thật.
- Tốc độ phụ thuộc relay công cộng và mạng; chưa công bố chỉ tiêu hiệu năng.
- Dự kiến 0.4.0: tự đổi tên khi trùng tệp, hợp nhất thư mục, đường dẫn dài, giới hạn băng thông và danh bạ thiết bị tin cậy. Các mục này đụng đến an toàn nên cần thiết kế riêng.

## 8. Câu hỏi thường gặp khi thuyết trình

**Vì sao không tự viết giao thức truyền?** Croc đã được dùng rộng, có mã hóa đầu cuối (PAKE). Tự viết giao thức mất nhiều thời gian và dễ lỗi bảo mật. CrocCoc tập trung vào trải nghiệm và kiểm tra an toàn phía Windows.

**Vì sao chọn Wails thay vì Electron?** Backend viết bằng Go, cùng ngôn ngữ với Croc; gói nhỏ hơn vì dùng WebView2 có sẵn của Windows.

**Relay là gì, nó có đọc được tệp không?** Relay là máy chủ trung gian giúp hai máy tìm nhau khi không nối trực tiếp được. Nó chỉ thấy dữ liệu đã mã hóa. Người dùng có thể chạy relay riêng.

**Nếu đóng ứng dụng giữa chừng thì sao?** Staging nằm trong thư mục tạm riêng; mục chưa publish không xuất hiện ở đích. Phiên bị gián đoạn có thể được tiếp tục nếu đủ điều kiện.

**Vì sao menu Explorer không gửi ngay?** Chủ đích an toàn: một cú bấm chuột phải không được tự tạo mã chia sẻ tệp. Người dùng luôn xem lại danh sách trước khi gửi.
