export type Lang = 'vi' | 'en'
export let lang: Lang = (localStorage.lang as Lang) || (navigator.language.startsWith('vi') ? 'vi' : 'en')
export const setLang = (l: Lang) => {
  lang = localStorage.lang = l
  document.documentElement.lang = l
}
document.documentElement.lang = lang

export const t = (vi: string, en: string) => (lang === 'vi' ? vi : en)
export const tx = (o?: Record<string, string> | null) => o?.[lang] || o?.en || o?.vi || ''

const messages: Record<string, string> = {
  'wrong name, password or code': 'Sai tên đăng nhập, mật khẩu hoặc mã',
  'your role does not allow this': 'Vai trò của bạn không có quyền làm việc này',
  'choose your own password first': 'Hãy đặt mật khẩu của riêng bạn trước',
  'choose a password different from the current one': 'Hãy chọn mật khẩu khác mật khẩu hiện tại',
  'at least one administrator must remain': 'Phải còn ít nhất một quản trị viên',
  'account name: 2 to 32 characters, a-z 0-9 . _ -, starting with a letter': 'Tên đăng nhập dài 2 đến 32 ký tự, gồm a-z, 0-9 và . _ -, bắt đầu bằng chữ cái',
  'only an administrator can upload a zip here, because this app is not isolated from the server': 'Chỉ quản trị viên được tải zip lên app này, vì app không được tách riêng khỏi máy chủ',
  'app not found': 'Không tìm thấy ứng dụng, hoặc bạn chưa được giao ứng dụng này',
  'code required': 'Nhập mã 6 số từ ứng dụng xác thực',
  'too many attempts, wait 15 minutes': 'Thử sai quá nhiều lần, hãy đợi 15 phút',
  'another operation is running for this app, try again shortly': 'Ứng dụng đang bận việc khác, hãy thử lại sau ít phút',
  'deploy the app first': 'Hãy deploy ứng dụng trước',
  'start command is required': 'Cần nhập lệnh chạy',
  'name: 2 to 32 characters, a-z 0-9 and -, starting with a letter': 'Tên dài 2 đến 32 ký tự, gồm a-z, 0-9 và dấu -, bắt đầu bằng chữ cái',
  'current password is wrong': 'Mật khẩu hiện tại không đúng',
  'password needs at least 12 characters': 'Mật khẩu cần ít nhất 12 ký tự',
  'Docker is not installed on this machine': 'Máy này chưa cài Docker',
  'set a git repository or upload a zip first': 'Hãy thêm kho git hoặc tải lên file zip trước',
}
export const say = (m: string) => (lang === 'vi' && messages[m]) || m

const actions: Record<string, string> = {
  login: 'Đăng nhập', 'login failed': 'Đăng nhập sai', deploy: 'Deploy', 'deploy zip': 'Deploy từ zip', 'deploy failed': 'Deploy lỗi',
  'push deploy': 'Deploy khi push', create: 'Tạo ứng dụng', delete: 'Xoá ứng dụng', start: 'Chạy', stop: 'Dừng', restart: 'Khởi động lại',
  backup: 'Sao lưu', 'backup failed': 'Sao lưu lỗi', command: 'Chạy lệnh', 'plugin action': 'Thao tác plugin', 'plugin added': 'Thêm plugin',
  'plugin removed': 'Gỡ plugin', 'settings saved': 'Lưu cài đặt', settings: 'Đổi cài đặt panel', certificate: 'Cài chứng chỉ', 'file saved': 'Lưu file',
  'file mkdir': 'Tạo thư mục', 'file delete': 'Xoá file', 'file rename': 'Đổi tên file', 'password changed': 'Đổi mật khẩu',
  '2FA on': 'Bật xác thực hai bước', '2FA off': 'Tắt xác thực hai bước', 'access reset': 'Đặt lại quyền truy cập',
  'account added': 'Thêm tài khoản', 'account changed': 'Đổi quyền tài khoản', 'account reset': 'Đặt lại mật khẩu', 'account removed': 'Xoá tài khoản',
}
export function actionName(a: string) {
  if (lang !== 'vi') return a
  return actions[a] || a.replace(/^rollback/, 'Quay về bản').replace(/^restore/, 'Khôi phục')
}

const locale = () => (lang === 'vi' ? 'vi-VN' : 'en-GB')
export const when = (s: string) => new Date(s).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' })
/** "5 minutes ago", up to a week back; then the date. */
export function ago(s: string) {
  const sec = (Date.now() - +new Date(s)) / 1000
  if (sec > 7 * 86400) return when(s)
  const f = new Intl.RelativeTimeFormat(lang, { numeric: 'auto' })
  return sec < 60 ? t('vừa xong', 'just now') : sec < 3600 ? f.format(-Math.floor(sec / 60), 'minute') : sec < 86400 ? f.format(-Math.floor(sec / 3600), 'hour') : f.format(-Math.floor(sec / 86400), 'day')
}
export const day = (s: string) => new Date(s).toLocaleDateString(locale())
export const clock = (sec: number) => new Date(sec * 1000).toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit' })
export function size(n = 0) {
  const u = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  while (n >= 1000 && i < 4) { n /= 1024; i++ }
  return n.toLocaleString(locale(), { maximumFractionDigits: i > 2 ? 1 : 0 }) + ' ' + u[i]
}
export function duration(s: number) {
  const d = Math.floor(s / 86400), h = Math.floor((s % 86400) / 3600)
  if (d) return `${d} ${t('ngày', 'd')} ${h} ${t('giờ', 'h')}`
  return h ? `${h} ${t('giờ', 'h')}` : `${Math.floor(s / 60)} ${t('phút', 'min')}`
}
