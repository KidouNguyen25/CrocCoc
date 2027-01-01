# Changelog

## 0.4.1 — Windows x64 (2027-01-01)

- Sửa lỗi điện thoại không ghép đôi được bằng mã QR khi tên máy tính có dấu, ví dụ "Máy bàn".

## 0.4.0 — Android (2027-01-01)

- Bản Android đầu tiên, tải APK từ GitHub Release `android-v0.4.0`. Cần Android 10 trở lên.
- Điện thoại mới dùng tên mẫu máy làm tên thiết bị.
- Đã thử trên máy ảo Android 16, chưa nghiệm thu trên điện thoại thật.

## 0.4.0 — Windows x64 (2027-01-01)

### Product
- Ghép đôi thiết bị một lần bằng mã QR hoặc mã dán. Sau đó gửi tệp, thư mục và văn bản bằng một chạm, không cần mã kết nối.
- Ứng dụng Android quét mã QR bằng camera. Việc đọc mã chạy trên máy, không dùng dịch vụ ngoài.
- Truyền thẳng trong mạng nội bộ qua relay chạy ngay trong ứng dụng desktop. Khi không có đường nội bộ, phiên dùng relay đã cấu hình.
- Hàng đợi tự chạy: gửi cho nhiều thiết bị, tự gửi khi thiết bị trực tuyến lại, thử lại khi lỗi.
- Tự nhận tệp từ thiết bị được chọn, có giới hạn dung lượng. Tệp thực thi luôn cần người dùng đồng ý.
- Giờ yên lặng: tắt thông báo và tạm dừng tự nhận trong khung giờ đã đặt.
- Gửi nhanh văn bản, liên kết và clipboard giữa các thiết bị đã ghép đôi.
- Tìm thiết bị: máy kia phát âm thanh cho tới khi được tắt.
- Nén nhiều mục thành một tệp ZIP trước khi gửi. Nội dung đã nén sẵn được lưu nguyên, không nén lại.
- Desktop: dán ảnh chụp màn hình hoặc tệp bằng Ctrl+V để gửi.
- Desktop: theo dõi một thư mục và tự gửi tệp mới trong đó.
- Desktop: giữ máy thức khi đang truyền. Có thể cho máy ngủ hoặc tắt khi truyền xong, với 60 giây để hủy.
- Tự xếp tệp nhận theo ngày hoặc theo thiết bị. Khi trùng tên, tệp mới được đổi tên.
- Thống kê số tệp, dung lượng và tốc độ. Số liệu chỉ nằm trên máy.
- Kiểm tra kết nối: báo tình trạng bộ truyền tệp, mạng nội bộ, relay, thiết bị đã ghép đôi và thư mục nhận.

### Engineering
- Kênh giữa các thiết bị đã ghép đôi dùng TCP 47920. Hai bên chứng minh khóa ECDSA P-256 trước khi trao đổi, mỗi kết nối có khóa mã hóa riêng.
- Relay nội bộ dùng cổng 47921–47925 và đổi mật khẩu mỗi lần ứng dụng chạy.
- Khi một bên từ chối hoặc dừng phiên, bên kia được báo ngay. Phiếu hỏi nhận tệp tự đóng và hàng đợi không gửi lại tệp đã bị từ chối.
- Thiết bị cần ghép đôi lại chỉ được gửi yêu cầu ghép đôi, không gửi được tệp hay văn bản.
- Ứng dụng Android không thêm phụ thuộc cho camera và mã QR.

### Known limits
- Điện thoại không làm relay, nên hai điện thoại luôn truyền qua relay đã cấu hình.
- Ứng dụng Android chưa phát hành: mới có APK debug, chưa nghiệm thu trên điện thoại thật.
- Hành động ngủ và tắt máy chưa được chạy thử tới bước cuối.
- Windows Firewall có thể hỏi quyền khi ứng dụng mở cổng trong mạng nội bộ.

## 0.3.0 — Windows x64 (2026-12-15)

### Product
- Menu chuột phải Explorer "Gửi bằng CrocCoc" cho tệp và thư mục (tùy chọn khi cài đặt). Mục chọn chỉ vào danh sách xem trước; người dùng vẫn bấm gửi.
- Hiển thị tốc độ và thời gian còn lại, ước tính từ tiến độ trong khoảng 8 giây gần nhất.
- Lịch sử truyền được giữ giữa các lần chạy, chỉ lưu mã phiên nội bộ, hướng, trạng thái và thời điểm; không lưu mã kết nối, tên tệp hay đường dẫn. Có nút xóa lịch sử.
- Mã QR cho mã kết nối, chỉ hiện khi người dùng yêu cầu.
- Giao diện tiếng Anh và bộ chọn ngôn ngữ; tiếng Việt vẫn là mặc định.
- Chạy nền trong khay hệ thống (tùy chọn, mặc định tắt): đóng cửa sổ chỉ ẩn ứng dụng, phiên truyền vẫn chạy.

### Engineering
- Workflow Windows QA chạy trên `main` và mọi pull request.
- Installer smoke kiểm tra mục menu Explorer được tạo và gỡ.
- Thêm phụ thuộc frontend `qrcode-generator` (MIT, không có phụ thuộc con).

### Known limits
- Các tính năng mới chưa được nghiệm thu trên nhiều máy Windows thật; Authenticode vẫn chưa có.
- Chưa làm: tự đổi tên khi trùng tệp, hợp nhất thư mục, đường dẫn dài, giới hạn băng thông, danh bạ thiết bị tin cậy (dự kiến 0.4.0).

## 0.2.1-rc.1 — Windows x64 release candidate (2026-12-02)

### Product
- Gửi nhiều tệp và thư mục bằng mã kết nối; chia sẻ mã qua các kênh bên ngoài.
- Xem manifest tệp đến, chọn nội dung muốn nhận và xác nhận trước khi ghi dữ liệu.
- Theo dõi trạng thái/tiến độ, hủy phiên và phục hồi trạng thái phiên khi UI bỏ lỡ sự kiện.
- Hỗ trợ tiếp tục phiên truyền bị gián đoạn bằng worker Croc đã ghim; staging và publish có kiểm tra toàn vẹn, không ghi đè tệp đích.
- Cấu hình relay công cộng hoặc relay riêng ngay trong ứng dụng (mật khẩu lưu bằng Windows Credential Manager); biến môi trường `CROCCOC_RELAY_*` vẫn ghi đè và khóa phần cài đặt này.
- Tối đa bốn phiên truyền đồng thời, hủy riêng từng phiên; tìm thiết bị trong LAN (tùy chọn, mặc định tắt).
- Giao diện desktop có thanh điều hướng cố định và vùng nội dung cuộn độc lập; tối ưu bố cục gửi/nhận.

### Reliability and security
- Worker Croc v11.6.4 được build từ upstream commit đã ghim, áp patch manifest/resume và xác minh SHA-256.
- IPC dùng pipe riêng; thông tin kết nối và mật khẩu relay không truyền qua argv hoặc environment của worker.
- Nhận tệp theo cơ chế consent-first, selective receive, staging và publish no-replace.
- Retry có giới hạn; xử lý snapshot/event cũ và lỗi terminal để không làm mất trạng thái phiên.

### Windows package
- Có gói portable ZIP và installer Inno Setup cho Windows 10/11 x64.
- Gói chứa worker, license, CycloneDX SBOM, release manifest và SHA-256 checksums.
- Installer kiểm tra WebView2 Runtime và chỉ dùng Microsoft-signed bootstrapper đã xác minh.
- Windows package candidate và installer smoke (install, installed-file hashes, uninstall) đã PASS trên GitHub-hosted Windows runner.

### Validation
- Frontend: 43/43 tests và production build PASS.
- Windows QA: native tests/vet, transfer race tests và worker IPC acceptance PASS.
- Windows package candidate: build, installer smoke và artifact upload PASS.
- Chủ dự án xác nhận đã kiểm thử ứng dụng thực tế và truyền tệp hoạt động. Ma trận kiểm thử thủ công chi tiết vẫn được ghi riêng trong release checklist.

### Known limits
- LAN discovery là tùy chọn, mặc định tắt, chỉ hiển thị nhãn chưa xác minh và không tự kết nối hay trao đổi mã; chưa được nghiệm thu trên mạng LAN, firewall và nhiều card mạng thật. Khả năng truyền vẫn phụ thuộc relay công cộng hoặc relay riêng và chính sách mạng.
- Chưa có chứng thư Authenticode; Windows SmartScreen/Defender reputation warnings vẫn có thể xuất hiện.
- Candidate artifact không phải GitHub Release chính thức. Bản phát hành chính thức cần được tạo từ `main` qua protected release workflow và signed web-trust manifest.
- Chưa có bằng chứng đầy đủ cho ma trận máy Windows 10/11 sạch, thiếu WebView2, clipboard history/cloud clipboard, accessibility và toàn bộ tình huống phục hồi/rollback.
- Automatic update installation vẫn bị khóa cho tới khi hoàn tất các cổng nghiệm thu native installer và rollback.

Xem [release checklist](docs/release-checklist.md), [release process](docs/release.md) và [signing policy](CODE_SIGNING.md).
