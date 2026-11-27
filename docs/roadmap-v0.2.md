# CrocCoc 0.2.0 — kế hoạch triển khai

Baseline: a597200 (0.1.0-rc.1). Nhánh develop/v0.2.0; không thay đổi main, không tái sử dụng bằng chứng nghiệm thu của bản cũ. Đây là đặc tả mục tiêu, không phải công bố tính năng đã hoàn thành.

| ID | Yêu cầu | Điều kiện nghiệm thu | Phụ thuộc |
| --- | --- | --- | --- |
| CC-201 | Kéo thả native tệp/thư mục | Đường dẫn thật từ host, loại trùng, giữ picker bàn phím; từ chối nguồn không an toàn bằng cùng preflight | Host |
| CC-202 | Thông báo cập nhật | Đọc release ổn định từ repo chính thức qua HTTPS, so SemVer, giới hạn timeout, không tải/chạy tự động; kiểm chữ ký và hash trước cài | Release |
| CC-203 | Thông báo hệ điều hành | Một thông báo cho mỗi terminal ID; không chứa mã, đường dẫn hay tên tệp; tùy chọn tắt; lỗi thông báo không đổi kết quả truyền | Platform |
| CC-204 | Việt hóa lỗi | Ánh xạ toàn bộ mã ICD, hỗ trợ reject chuỗi và object; không hiện thông báo thô không xác minh; hướng xử lý rõ | Frontend |
| CC-205 | Cấu hình relay | Default hoặc private rõ ràng; xác thực endpoint, lưu bí mật bằng kho OS, không log; áp dụng nguyên tử cho phiên mới, không fallback ngầm | Platform, session |
| CC-206 | Reconnect | Chỉ retry lỗi mạng có thể phục hồi, backoff có jitter và giới hạn, hủy được; không retry lỗi bảo mật/consent/publish | Engine |
| CC-207 | Resume | Khảo sát protocol Croc đã pin trước; manifest/digest và peer xác thực lại, checkpoint riêng theo phiên, kiểm lại chunk, không publish dở; không tuyên bố resume nếu chỉ restart | Engine, staging |
| CC-208 | LAN discovery | Opt-in mDNS, TTL, dừng khi tắt; không quảng bá mã hay tên tệp; discovery không xác thực danh tính, nhận vẫn cần consent | Network |
| CC-209 | Đa phiên | Registry ID/revision riêng, quota bounded, khóa nguồn/đích chống xung đột, cancel từng phiên, cleanup và shutdown toàn bộ an toàn | Engine, platform |
| CC-210 | Linux/macOS | Adapter filesystem no-follow/no-replace, clipboard fail-closed, process ownership, notifications/keychain; build và QA native trên từng OS | Platform |

## Thiết kế và cổng thực hiện

- Giữ hợp đồng v0.1 trong giai đoạn chuyển tiếp; thêm capability rõ ràng và chỉ mở UI khi host thực sự hỗ trợ.
- Trước CC-206/207/209: thiết kế registry, lifecycle, khóa tài nguyên, protocol compatibility và retention. Chứng minh reconnect/resume bằng fault injection và hash hai đầu. Không nới staging, pin worker, consent hay giới hạn đường dẫn.
- Trước CC-210: tách các primitive phụ thuộc OS, kiểm thử symlink/hardlink, race, rename no-replace và crash recovery trên mỗi filesystem mục tiêu. Không thay stub bằng hành vi giả thành công.
- SRS/ICD/architecture/threat model/RTM và test fixtures cập nhật theo từng thay đổi được review. Một đầu việc tương ứng một commit; CI local trước push, không tự merge main.
- Gate cuối: E2E Windows ↔ Windows/Linux/macOS, nhiều phiên và xung đột đích, ngắt mạng, reboot, từ chối consent, clipboard, relay riêng, LAN spoof, signature và installer trên từng OS. Không phát hành nếu còn lỗi P0/P1 hoặc thiếu evidence bắt buộc.
