# Spike engine cho Android

Mục tiêu: xác nhận engine Croc v11.6.4 đã vá (cùng commit và patch với worker Windows) chạy được trên Android trước khi viết ứng dụng. Đây là spike, không phải sản phẩm phát hành.

## Chạy lại

```bash
ANDROID_NDK_HOME=/path/to/ndk/28.2.13676358 ./backend/engine-spike/android/build.sh
```

Script tạo `.tmp/android-build/` và build worker cho `arm64-v8a`, `armeabi-v7a`, `x86_64` (API 29).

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

## Chưa kiểm

- Thiết bị thật và ABI arm (mới build, chưa chạy).
- Android 10 (API 29), mức tối thiểu.
- Giao thức IPC đầy đủ giữa host và worker trên Android (host Kotlin chưa có).
- Chạy engine trong ứng dụng: nhúng thư viện hay chạy tiến trình con chưa quyết định.
- Đọc/ghi qua Storage Access Framework, chạy nền, mạng LAN thật, hotspot.
