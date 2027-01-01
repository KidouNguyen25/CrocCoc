import { tr } from '../i18n.ts'

// Stable, user-facing errors. Never echo arbitrary native rejection strings.
const messages = {
  NOT_INTEGRATED: 'Bộ truyền tệp chưa được tích hợp. Hãy cài bản CrocCoc chính thức.',
  BUSY: 'Đang có phiên truyền hoặc đang dọn tài nguyên. Hãy chờ phiên hiện tại kết thúc.',
  INVALID_INPUT: 'Thông tin chưa hợp lệ. Hãy kiểm tra mã kết nối, tệp và thư mục đã chọn.',
  ENGINE_UNAVAILABLE: 'Bộ truyền tệp chưa sẵn sàng. Hãy mở lại ứng dụng hoặc kiểm tra bộ cài và cấu hình relay.',
  UNSUPPORTED_DESTINATION: 'Thư mục lưu không được hỗ trợ. Hãy chọn thư mục cục bộ hợp lệ.',
  SOURCE_UNAVAILABLE: 'Không thể đọc nguồn. Hãy kiểm tra quyền truy cập và chọn lại tệp hoặc thư mục.',
  UNSAFE_OFFER: 'Danh sách tệp nhận không an toàn. Hãy yêu cầu người gửi kiểm tra và tạo phiên mới.',
  DESTINATION_CONFLICT: 'Đã có tệp hoặc thư mục trùng tên ở đích. Hãy chọn thư mục lưu khác; dữ liệu cũ không bị ghi đè.',
  RESOURCE_LIMIT: 'Phiên vượt giới hạn tài nguyên. Hãy kiểm tra dung lượng trống và chia nhỏ dữ liệu.',
  PEER_TIMEOUT: 'Thiết bị bên kia chưa phản hồi. Hãy kiểm tra mạng và mã kết nối trước khi thử lại.',
  OFFER_TIMEOUT: 'Đề nghị nhận đã hết hạn. Hãy yêu cầu người gửi tạo phiên mới.',
  SOURCE_CHANGED: 'Nguồn đã thay đổi trong quá trình truyền. Hãy đóng chương trình đang sửa tệp và gửi lại.',
  TRANSFER_FAILED: 'Không thể hoàn tất truyền tệp. Hãy kiểm tra mạng và trạng thái hai thiết bị.',
  PUBLISH_FAILED: 'Không thể đưa toàn bộ dữ liệu vào thư mục lưu. Hãy kiểm tra dữ liệu đã nhận trước khi thử lại.',
  CLEANUP_FAILED: 'Chưa thể dọn hết tài nguyên của phiên. Hãy chờ hoặc mở lại ứng dụng trước khi tạo phiên mới.',
  COPY_UNSAFE: 'Không thể sao chép mã an toàn. Hãy đọc mã trực tiếp và nhập thủ công.',
  OS_ACTION_FAILED: 'Thao tác hệ điều hành thất bại. Hãy kiểm tra quyền truy cập và thử lại.',
  PEER_OFFLINE: 'Thiết bị đang ngoại tuyến. Hãy mở CrocCoc trên thiết bị đó và dùng chung mạng.',
  PEER_UNREACHABLE: 'Không kết nối được tới địa chỉ này. Hãy kiểm tra mạng và tường lửa.',
  PEER_BUSY: 'Thiết bị kia đang bận. CrocCoc sẽ thử lại sau.',
  PEER_HIDDEN: 'Thiết bị kia đang ở chế độ ẩn.',
  PEER_UNTRUSTED: 'Thiết bị kia chưa ghép đôi với máy này. Hãy ghép đôi lại.',
  PEER_PROTOCOL: 'Thiết bị kia dùng phiên bản CrocCoc không tương thích. Hãy cập nhật cả hai.',
  PEER_BLOCKED: 'Thiết bị này đang bị chặn.',
  PEER_NOT_FOUND: 'Thiết bị này không còn trong danh sách ghép đôi.',
  PEER_LIMIT: 'Danh sách thiết bị đã đầy. Hãy xóa bớt thiết bị cũ.',
  LAN_ROUTE_UNAVAILABLE: 'Không đi thẳng trong LAN được và relay đang tắt cho thiết bị ghép đôi.',
  NOT_ACCEPTED: 'Thiết bị kia từ chối hoặc không trả lời.',
  PAIRING_INVALID: 'Chuỗi ghép đôi không hợp lệ. Hãy tạo mã mới trên thiết bị kia.',
  PAIRING_EXPIRED: 'Mã ghép đôi đã hết hạn. Hãy tạo mã mới và kiểm tra giờ của hai thiết bị.',
  PAIRING_REPLAYED: 'Mã ghép đôi này đã được dùng. Hãy tạo mã mới.',
  IDENTITY_CHANGED: 'Khóa của thiết bị này đã thay đổi. Hãy xóa thiết bị rồi ghép đôi lại nếu bạn tin cậy nó.',
  RATE_LIMITED: 'Có quá nhiều yêu cầu. Hãy đợi một phút rồi thử lại.',
  INVALID_IMPORT: 'Dữ liệu cấu hình không hợp lệ.',
  IDENTITY_STORAGE_FAILED: 'Không thể lưu khóa thiết bị vào kho bảo mật của hệ điều hành.',
} as const

export type TransferErrorCode = keyof typeof messages

function knownCode(value: unknown): TransferErrorCode | undefined {
  if (typeof value !== 'string') return undefined
  const match = /^([A-Z][A-Z_]+)(?=:|$)/.exec(value)
  const code = match?.[1]
  return code && Object.hasOwn(messages, code) ? code as TransferErrorCode : undefined
}

export function describeTransferError(error: unknown, fallback = 'Thao tác thất bại. Hãy kiểm tra trạng thái ứng dụng và thử lại.'): string {
  let code = knownCode(error)
  if (!code && error !== null && typeof error === 'object') {
    const record = error as { code?: unknown; message?: unknown }
    code = knownCode(record.code) ?? knownCode(record.message)
  }
  return tr(code ? messages[code] : fallback)
}
