# Engine Android

Engine của ứng dụng Android là worker Croc v11.6.4 đã vá (cùng commit và patch với worker Windows), đóng gói thành `libcroccoc.so` và chạy như tiến trình con qua cùng giao thức dòng JSON (wire version 3).

## Build ứng dụng

Cần Go 1.27.5, NDK 28.2.13676358, JDK 17 trở lên và Android SDK. Bước đầu tạo engine, bước sau build APK:

```bash
ANDROID_NDK_HOME=/path/to/ndk/28.2.13676358 ./backend/engine-spike/android/build.sh
cd android && ./gradlew :app:testDebugUnitTest :app:assembleDebug
```

`build.sh` đặt engine cho `arm64-v8a`, `armeabi-v7a`, `x86_64` vào `android/app/src/main/jniLibs/` (không commit). APK nằm trong `android/app/build/outputs/apk/debug/` (universal và theo ABI, ký debug).

## Kết quả ngày 2026-12-16

Môi trường: máy Windows x64, Go 1.27.5, NDK 28.2.13676358, emulator Android 15 (API 35, x86_64).

| Kiểm tra | Kết quả |
| --- | --- |
| Build worker cho ba ABI | PASS |
| Test manifest, đồng ý, hủy, loopback và resume hook của Croc (`TestCrocCoc*`) trên emulator | PASS |
| Test của worker (`backend/engine-spike/worker`) trên emulator | PASS |
| Croc CLI đã vá: Windows gửi Android (một tệp 8 MiB và một thư mục 5 tệp), qua relay chạy trên máy host | PASS, SHA-256 khớp |
| Croc CLI đã vá: Android gửi Windows (một cây thư mục, có tệp 5 MiB), qua cùng relay | PASS, SHA-256 khớp |

## Phát hiện: Android cấm hardlink

SELinux của Android trả `EACCES` cho `linkat`. Đường nhận "bundle" của Croc dùng hardlink để công bố tệp mà không ghi đè. Croc chỉ coi `EPERM` là "không hỗ trợ", nên mọi lần nhận nhiều tệp đều thất bại với `permission denied`.

`croc-v11.6.4-android.patch` coi thêm `EACCES` trên Android là "không hỗ trợ". Croc khi đó chuyển sang truyền từng tệp. Bản vá chỉ áp cho build Android; worker Windows và hash đã ghim không đổi.

Hai test `receivefs` kiểm trực tiếp primitive hardlink (`TestPublicationCapabilityAndProbeCleanup`, `TestPublishNewRefusesLateConflict`) vẫn FAIL trên Android, đúng như giới hạn của hệ điều hành.

Hệ quả cho thiết kế: lớp publish của Android không được dựa vào hardlink để đảm bảo không ghi đè.

## Ứng dụng Android trên emulator Android 15 (x86_64)

Đầu kia là engine của CrocCoc Windows 0.3.0 đã cài (hoặc Croc CLI cùng nguồn), qua relay trên máy host.

| Kiểm tra | Kết quả |
| --- | --- |
| Nhận từ Windows: xem danh sách, đồng ý, lưu vào Downloads | PASS, SHA-256 khớp |
| Từ chối lời mời: không lưu gì | PASS |
| Hủy khi đang chờ: không còn tiến trình engine | PASS |
| Gửi thư mục chọn bằng bộ chọn hệ thống, tên có dấu | PASS, SHA-256 khớp |
| Gửi tệp đến từ menu Chia sẻ | PASS, SHA-256 khớp |
| Nhận 200 MiB khi ứng dụng ở nền | PASS, SHA-256 khớp |

## Giới hạn hiện tại

- Chỉ truyền qua relay; chưa có LAN trực tiếp, hotspot, dò thiết bị.
- Thư mục rỗng không được lưu trên Android (MediaStore không tạo được thư mục rỗng).

## Chưa kiểm

- Thiết bị thật và ABI arm (mới build, chưa chạy).
- Android 10 (API 29), mức tối thiểu.
- Mạng di động, mất mạng giữa chừng, pin yếu, truyền rất lớn.
- Relay công cộng.
