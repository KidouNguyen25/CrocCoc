# Microsoft Store listing draft — CrocCoc

> Owner review required. This is suggested Store listing copy, not a submitted listing.

## Product metadata

- **Display name:** CrocCoc
- **Suggested category:** Utilities
- **Architecture:** Windows x64
- **Minimum OS:** Windows 10 22H2 (10.0.19045.0) or Windows 11
- **Support:** https://github.com/KidouNguyen25/CrocCoc/issues
- **Privacy policy:** https://croccoc.vercel.app/privacy (publish and verify the draft first)
- **Pricing:** owner decision; the current submission guide assumes Free for the first listing.
- **Age rating:** complete Partner Center's questionnaire based on the actual app; do not copy a rating without answering the questions.

## Vietnamese listing

### Short description

Chuyển tệp và thư mục giữa hai máy Windows bằng một mã kết nối — chọn nội dung muốn nhận, theo dõi tiến độ và tiếp tục phiên truyền khi mạng gián đoạn.

### Full description

CrocCoc giúp gửi tệp trực tiếp giữa hai máy Windows mà không cần tạo tài khoản CrocCoc hay tải tệp lên một kho lưu trữ đám mây.

**Cách sử dụng**
1. Chọn tệp hoặc thư mục cần gửi trên máy nguồn.
2. Tạo mã kết nối và chia sẻ mã đó với máy nhận.
3. Máy nhận xem danh sách nội dung được gửi đến, chọn những mục muốn nhận và xác nhận trước khi ghi dữ liệu.
4. Theo dõi tiến độ truyền, hủy phiên khi cần hoặc tiếp tục phiên truyền được hỗ trợ sau khi kết nối gián đoạn.

**Tính năng**
- Gửi nhiều tệp và thư mục trong cùng một phiên.
- Kết nối hai máy bằng mã chia sẻ.
- Xem trước danh sách tệp và chọn nội dung muốn nhận.
- Theo dõi tiến độ và trạng thái truyền.
- Hỗ trợ hủy phiên và phục hồi phiên truyền trong các tình huống được hỗ trợ.
- Kiểm tra tính toàn vẹn dữ liệu và bảo vệ tệp đích khi công bố tệp nhận.
- Cập nhật tự động qua Microsoft Store đối với bản cài đặt từ Store.

CrocCoc sử dụng giao thức Croc với mã hóa đầu-cuối; dữ liệu truyền đi qua relay để kết nối hai thiết bị. Relay có thể xử lý thông tin mạng như địa chỉ IP, thời điểm kết nối và lưu lượng truyền. CrocCoc không cung cấp dịch vụ lưu trữ tệp đám mây.

**Yêu cầu:** Windows 10 phiên bản 22H2 trở lên hoặc Windows 11, kiến trúc x64 và Microsoft Edge WebView2 Runtime.

## English listing

### Short description

Transfer files and folders between Windows PCs with a connection code. Choose what to receive, follow transfer progress, and recover supported interrupted sessions.

### Full description

CrocCoc helps you transfer files between two Windows PCs without creating a CrocCoc account or uploading files to a cloud-storage account.

**How it works**
1. Select the files or folders to send.
2. Create a connection code and share it with the receiving PC.
3. Review the incoming file manifest, select the items to receive, and confirm before files are written.
4. Follow transfer progress, cancel a session when needed, or resume supported interrupted sessions.

**Features**
- Send multiple files and folders in one session.
- Connect two PCs with a share code.
- Review incoming items and selectively receive files.
- Monitor transfer progress and session status.
- Cancel transfers and recover supported interrupted sessions.
- Verify data integrity and protect existing destination files when publishing received files.
- Receive app updates through Microsoft Store when installed from the Store.

CrocCoc uses the Croc protocol with end-to-end encryption. Transfer traffic is forwarded through a relay to connect the devices. Relay operators may process network metadata such as IP addresses, connection times and traffic volume. CrocCoc does not provide cloud file storage.

**Requirements:** Windows 10 version 22H2 or later, or Windows 11; x64 architecture; Microsoft Edge WebView2 Runtime.

## Screenshot plan

Use real screenshots from the release build, with no fabricated users, fake transfer counts or unimplemented features. Capture at least these screens:

1. Main send screen with the connection code.
2. Receiver screen after entering a code.
3. Incoming manifest with selective receive choices.
4. Active transfer showing progress and cancel action.
5. Completed transfer status and the received files.

Use clear, readable UI at the exact screenshot sizes requested by Partner Center. Keep the app's actual language and layout; do not add unsupported claims as image text.

## Before publishing

- [ ] Owner approves the Vietnamese and English descriptions.
- [ ] Owner confirms pricing, availability markets and public/hidden discoverability.
- [ ] Capture the real screenshots from the exact MSIX build.
- [ ] Publish and verify the privacy policy page.
- [ ] Verify the support URL is monitored.
- [ ] Complete the age-rating questionnaire.
- [ ] Review package validation and certification notes in Partner Center.
