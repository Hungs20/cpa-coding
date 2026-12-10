# CPACoding — Native CLIProxyAPI v8 Coding Plugin

Plugin tích hợp trực tiếp vào **CLIProxyAPI v8+** (`management.html`), tối ưu cho quy trình coding với Claude Code, Codex CLI, OpenCode, Pi Agent, DeepSeek Harness (`dsh`), Cursor/Cline. Hỗ trợ cài đặt qua GitHub Plugin Store và đồng bộ giá động từ `https://models.dev/api.json`.

## Tính năng chính
- **Live Router Topology & Thống kê Token/Cache**: Mô phỏng luồng request trực tiếp tới từng upstream provider, thống kê Input (uncached), Output, Cache Read, Cache Write, Reasoning tokens, Cache Hit Rate và tiền tiết kiệm theo từng **Model** hoặc **Provider**.
- **Request / Response & Coding Inspector**: Bắt trực tiếp payload qua plugin hooks và lưu SQLite local; hỗ trợ xem System Prompt thu gọn, danh sách Tools, Tool Calls & Tool Results, Thinking blocks, highlight code/JSON, phân tách SSE theo frame, nút **Copy cURL**, và so sánh cache với request trước trong cùng phiên.
- **Giá model động (`models.dev`)**: Tự động đồng bộ khi khởi chạy, cập nhật định kỳ mỗi 24h hoặc bấm **Sync models.dev**, giữ nguyên các rule `custom`.
- **Combo Router (OmniRoute-style)**: Alias model ảo đăng ký vào `/v1/models` với các chiến lược `priority`, `round-robin`, `weighted`, `random`, `least-cost`, `fill-first`, drag-and-drop sắp xếp thứ tự, theo dõi cooldown từng target và test trực tiếp.
- **Auto Vision Routing**: Tự phát hiện request chứa ảnh (OpenAI Chat, OpenAI Responses, Anthropic, Gemini) và định tuyến sang chuỗi model vision cấu hình sẵn.
- **Playground**: Soạn nhiều lượt với vai trò System/User/Assistant, chỉnh tham số và khai báo tool qua JSON. Xem response, tool call, payload, fallback và so sánh hai lượt cạnh nhau. Tool call chỉ hiển thị để kiểm tra. Chi phí là ước tính khi có dữ liệu token và giá model.
- **CLI Setup (Đa ngôn ngữ EN / 中文 / VI)**: Tạo sẵn file cấu hình và lệnh terminal 1 dòng cho Claude Code, Codex CLI, OpenCode, Pi Agent, DeepSeek Harness (`dsh`), Cursor/Cline.

## Danh sách model combo

Plugin lưu thay đổi ngay. CLIProxyAPI cập nhật danh sách `/v1/models` khi nạp hoặc
cấu hình lại plugin. Có thể gọi trực tiếp bằng tên combo đã bật trước khi danh
sách được cập nhật.

API quản trị dùng `POST /combos` để tạo mới và trả HTTP 409 nếu tên đã tồn tại.
`PUT /combos` vẫn hỗ trợ upsert cho các caller hiện có. Khi đổi tên, truyền
tên hiện tại qua `?name=<tên-hiện-tại>`. Đổi sang tên đã dùng trả về HTTP 409.
Tên gốc đã bị xóa trả về HTTP 404. Combo đã xóa hoặc đổi tên qua API sẽ không
được nhập lại dưới tên cũ từ `model_chains`.

## Cài đặt qua CLIProxyAPI Plugin Store (GitHub)

```yaml
plugins:
  enabled: true
  dir: "plugins"
  store-sources:
    - "https://raw.githubusercontent.com/Hungs20/cpa-coding/main/plugin-store/registry.json"
  configs:
    cpa-coding:
      enabled: true
      db_path: "plugins/cpa-coding/dashboard.db"
      max_body_kb: 2048
      retention_days: 90
      dashboard_path: "/dashboard"
      dashboard_title: "CPACoding"
      pricing_url: "https://models.dev/api.json"
      pricing_sync_hours: 24
      redact_headers: true
      max_attempts: 3
      retry_statuses: [403, 429, 500, 502, 503]
```

## Dữ liệu lưu cục bộ

Plugin lưu nội dung request và response đã capture vào SQLite, gồm prompt, code và kết quả tool. Mặc định plugin che các header xác thực thông dụng, giới hạn kích thước payload lưu và dọn log theo thời hạn cấu hình. Giữ file SQLite ngoài Git và chỉ cấp quyền Management API cho người được phép xem log.

## Bản phát hành

[GitHub Releases](https://github.com/Hungs20/cpa-coding/releases/latest) cung cấp
ZIP cho macOS, Linux và Windows, mỗi hệ có bản AMD64 và ARM64. File
`checksums.txt` chứa SHA-256 của sáu ZIP để CLIProxyAPI Plugin Store kiểm tra.

## Build thủ công

```bash
chmod +x build.sh
./build.sh
```

Đặt file `cpa-coding.dylib` / `.so` / `.dll` vào `plugins/<os>/<arch>/` của CLIProxyAPI và mở trong `management.html` (mục **CPACoding**).
