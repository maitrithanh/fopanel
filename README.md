# fopanel

Panel deploy nhẹ, bảo mật, mã nguồn mở. Một file chạy duy nhất, không cần nginx, PHP, Python hay database.

*A small, secure, open-source deploy panel in a single binary. The interface is in Vietnamese and English.*

## Làm được gì

- **Deploy** từ git, file zip hoặc Docker Compose. Hỗ trợ trang tĩnh, ứng dụng web (Node, Python, Go...), tác vụ nền và proxy tới cổng có sẵn.
- **Không gián đoạn**: bản mới chạy ổn rồi mới chuyển sang, bản lỗi thì bản cũ vẫn phục vụ. Quay về bản trước bằng một nút.
- **HTTPS tự động** qua Let's Encrypt, hoặc dùng chứng chỉ của bạn.
- **Tự deploy khi push** từ GitHub, Gitea, GitLab.
- **Plugins**: MySQL, PostgreSQL, Redis, WordPress, Gitea, Uptime Kuma, hoặc plugin tự viết.
- Log, chạy lệnh, quản lý file, biến môi trường, lịch chạy, sao lưu và khôi phục.

## Cài đặt

Cần `git` để deploy từ kho git, và Docker nếu dùng plugin hoặc Compose.

Tải file cho hệ điều hành của bạn (hoặc tự build, cần Go 1.26 trở lên), rồi cài thành dịch vụ:

```sh
go build -o fopanel .
sudo ./fopanel install          # Linux (systemd), macOS
.\fopanel.exe install           # Windows, trong PowerShell quyền quản trị
```

Lệnh in ra mật khẩu và vân tay chứng chỉ. Mở `https://<địa chỉ máy>:9443`. Trình duyệt sẽ cảnh báo cho tới khi bạn đặt tên miền cho panel trong Cài đặt; hãy so vân tay SHA-256 trước khi bỏ qua cảnh báo.

Chỉ muốn chạy thử, không cần quyền quản trị:

```sh
./fopanel -listen 127.0.0.1:9443 -http 127.0.0.1:8080 -https 127.0.0.1:8443
```

| Lệnh | Việc |
|---|---|
| `sudo fopanel passwd -user lan` | Đặt lại mật khẩu của một tài khoản (không ghi `-user` thì là `admin`) |
| `sudo fopanel unlock` | Như trên, đồng thời tắt xác thực hai bước của tài khoản đó và danh sách IP. Nếu tài khoản không còn thì tạo lại với quyền quản trị |
| `sudo fopanel uninstall` | Gỡ dịch vụ, giữ nguyên dữ liệu |

Cập nhật: chạy `install` lại bằng bản mới, kèm các tuỳ chọn bạn đã dùng lần trước.

## Ứng dụng của bạn cần gì

- Lắng nghe trên cổng trong biến `PORT`.
- Ghi dữ liệu cần giữ (upload, SQLite) vào thư mục trong biến `DATA_DIR`. Thư mục mã nguồn được thay mới ở mỗi lần deploy.
- Với Compose: mở cổng dạng `127.0.0.1:${PORT}:80`, gắn dữ liệu vào `${DATA_DIR}/...`. Volume có tên vẫn chạy nhưng không nằm trong bản sao lưu.
- Trên Linux, cài runtime (Node, Python...) cho toàn hệ thống, vì dịch vụ không đọc được `/home` và `/root`.

## Tài khoản và quyền

Mỗi người có tên đăng nhập, mật khẩu và mã hai bước riêng. Quản trị viên thêm người trong mục Người dùng; panel tạo mật khẩu tạm, người nhận phải đổi khi đăng nhập lần đầu.

| Vai trò | Làm được gì |
|---|---|
| Quản trị | Mọi thứ, tương đương toàn quyền trên máy chủ |
| Deploy | Deploy, chạy, dừng, quay về bản cũ, xem log của app được giao |
| Chỉ xem | Xem trạng thái và log của app được giao |

- Người không phải quản trị không thấy biến môi trường, secret, file, dòng lệnh, sao lưu, nhật ký. Nhưng **log có thể chứa dữ liệu nhạy cảm** nếu app tự ghi ra, và người sửa được mã nguồn của app thì có thể làm cho app in ra biến môi trường.
- Vai trò Deploy chỉ tải được zip lên app đã được tách riêng khỏi máy chủ (panel chạy bằng root, và app không bật "Cho phép truy cập máy chủ").

## Viết plugin

Một thư mục gồm hai file, đưa lên git hoặc nén zip rồi thêm trong trang Plugins:

```
plugin.json     tên, mô tả, tham số, các nút thao tác
compose.yaml    các container
```

Xem mẫu trong [plugins/mysql](plugins/mysql). Tham số thành biến môi trường cho `compose.yaml`; `"generate": true` để panel tự tạo giá trị. `logo` và `website` là link https chính thức của dự án (trình duyệt tải logo thẳng từ đó, CSP chỉ mở đúng link này), `category` là `database`, `website` hoặc `tool`. Thao tác chạy lệnh trong container, tham số của thao tác bắt buộc có `pattern`.

Plugin là dữ liệu, không phải mã: không có gì trong đó chạy trực tiếp trên máy chủ.

## Bảo mật

- Trên Linux và macOS, khi cài làm dịch vụ, mỗi ứng dụng chạy bằng một user riêng, không đọc được dữ liệu của ứng dụng khác hay của panel.
- Compose và plugin bị từ chối nếu đòi quyền của máy chủ (privileged, gắn thư mục máy, docker.sock, mạng host, mở cổng ra internet), trừ khi bạn bật "Cho phép truy cập máy chủ".
- Panel luôn dùng HTTPS. Có xác thực hai bước, tài khoản riêng có phân quyền, khoá sau 5 lần sai, danh sách IP được phép, chống CSRF, CSP chặt và nhật ký thao tác.
- Webhook phải có chữ ký đúng.

Giới hạn cần biết:

- **Panel chạy bằng root** để tách user cho từng ứng dụng. Ai vào được panel là có toàn quyền máy chủ. Hãy bật xác thực hai bước, và nếu được thì chỉ mở panel qua SSH: `-listen 127.0.0.1:9443`.
- **Windows không tách user**: mọi ứng dụng chạy bằng tài khoản hệ thống. Chỉ chạy mã bạn tin tưởng.
- Biến môi trường và khoá lưu dạng thường trong thư mục dữ liệu, chỉ root đọc được. Bản sao lưu cũng không mã hoá và nằm trên cùng máy; hãy tải về nơi khác.

## Phát triển

```sh
go test -race .
cd ui && npm ci && npm run build   # chỉ khi sửa giao diện; kết quả ghi vào web/
./build.sh v0.1.0   # build cho mọi hệ điều hành vào dist/
```

Giao diện nằm trong [ui](ui): React, Tailwind và [shadcn/ui](https://ui.shadcn.com). Bản đã build nằm sẵn trong `web/` và được nhúng vào binary, nên máy chủ không cần Node. Khi phát triển, chạy panel rồi `npm run dev` trong `ui/`.

Giấy phép [MIT](LICENSE). Viết mới hoàn toàn, không dùng mã của aaPanel.
