# Changelog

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
