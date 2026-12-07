# Báo cáo kiểm tra hoạt động LN-ARC (từ A đến Z)

Ngày kiểm tra: 30/11 – 01/12/2026 · Máy: Windows 11, PostgreSQL 16 (Docker), Go 1.27.4

## 1. Kết luận

| Câu hỏi | Trả lời |
|---|---|
| Các thành phần của chương trình có ăn khớp nhau không? | **Có**, sau khi sửa các lỗi ở mục 3. Chuỗi skill → thu thập → ghi asset/fact → viết báo cáo → trang Reports chạy trọn. |
| Chạy task thật với LLM của bạn được không? | **Chưa.** Nhà cung cấp LLM trả về `403 Workspace access denied`. |

Chuỗi đầy đủ được kiểm bằng **LLM giả theo kịch bản**. Cách này chứng minh các thành phần nối đúng với nhau, **không** đánh giá chất lượng suy luận hay kết quả quét của model thật.

## 2. Việc cần bạn làm ngay

**Khôi phục quyền truy cập LLM.** Kiểm tra gói/workspace OpenCode Go hoặc đổi API key (cấu hình model ở `http://localhost:3000/system/llm`).

- Đã loại trừ: header phiên `x-opencode-session` được gửi đúng; key trong `.env` trùng key lưu trong ứng dụng; các task ngày 28/11 từng chạy được.
- Hệ quả khi chưa sửa: task vẫn tạo được nhưng đứng yên, 0 token, rồi kết thúc với trạng thái `timeout`.

## 3. Lỗi phát hiện và đã sửa

| # | Lỗi | Ảnh hưởng | Cách sửa | Kiểm lại |
|---|---|---|---|---|
| 1 | Giao diện gửi tên đăng nhập `LN-ARC`, backend chỉ nhận `LN-AI` | **Không đăng nhập được** khi bật xác thực | `server/auth.go` và test | Đăng nhập lấy được token, gọi API 200 |
| 2 | `python3` trỏ vào bản giả của Microsoft Store | Công cụ Python tùy chỉnh không chạy | `server/customtool.go` chỉ nhận trình thông dịch chạy được; xóa cấu hình cũ | Cài đặt trỏ về Python 3.13 thật |
| 3 | Bản cài mới không cấp skill `recon-report` cho planner | Planner báo `unknown skill`, không theo được mẫu báo cáo | `db/db.go` | Planner nạp skill thành công |
| 4 | Trang setup ghi `docker compose logs lnai` | Hướng dẫn sai tên service | Đổi thành `ln-arc` | Test giao diện 35/35 |

Lỗi 3 chỉ ảnh hưởng database tạo mới; database hiện tại của bạn đã có quyền này.

## 4. Kết quả từng lớp

### 4.1 Code

| Hạng mục | Kết quả |
|---|---|
| `go build`, `go vet` | Đạt |
| Kiểm kiểu TypeScript | Đạt |
| Test giao diện (5 file) | Đạt sau khi sửa lỗi 4 |
| `go test ./...` (database riêng `lnarc_test`) | 12 gói đạt; `db` và `server` còn test fail |

Test Go còn fail, đều không do lỗi chức năng đang dùng:

- `TestExplorationFlow`, `TestMigrateBuiltinEnglishTextPromptVariableMetadata`: test cũ, còn đòi dữ liệu "finding" đã gỡ ở chế độ chỉ recon.
- `TestSkillRelPath`: so sánh dấu `/`, Windows trả về `\`.
- `TestExecPython`: test tự gọi `python3`, gặp bản giả trên máy này.

Lần chạy toàn bộ diễn ra trước khi sửa lỗi 1–3. Sau đó chỉ chạy lại build, vet và nhóm test đăng nhập/Python.

### 4.2 Giao diện và API

Mở 26 trang bằng trình duyệt tự động: không có request lỗi, lỗi console hay thông báo lỗi. Việc này chỉ kiểm tra trang tải được, **chưa bấm thử các nút** (tạo, sửa, xóa, lọc, xuất file).

### 4.3 Đăng nhập (instance riêng, bật xác thực)

| Tình huống | Kết quả |
|---|---|
| Không có token | 401 |
| Sai mật khẩu | 401 |
| Token giả | 401 |
| Đúng mật khẩu | Lấy được token, gọi API 200 (sau khi sửa lỗi 1) |

### 4.4 Skill

- 21 skill trên đĩa, API liệt kê đủ 21; phần khai báo đầu file hợp lệ.
- 14 script Python không lỗi cú pháp; các file được `SKILL.md` tham chiếu đều tồn tại.
- Chỉ thử nạp thật 2 skill: `http-fingerprint` (worker) và `recon-report` (planner).

### 4.5 Chạy thử đầu–cuối

Mục tiêu: web giả chạy tại `127.0.0.1:8899`, dữ liệu giả. Không gửi request tới hệ thống bên ngoài. Instance và database tạm riêng.

| Bước | Công cụ | Kết quả |
|---|---|---|
| Tách mục tiêu | `set_goals` | Đạt |
| Giao việc | `add_intent` | Đạt |
| Worker nạp skill | `Skill http-fingerprint` | Đạt |
| Thu thập | `Bash` (`curl.exe`) | Mục tiêu nhận `/`, `/robots.txt`, `/static/app.js` |
| Ghi asset | `insert_assets` | Đạt |
| Ghi fact | `record_fact` | Đạt |
| Nạp mẫu báo cáo | `Skill recon-report` | Đạt (sau khi sửa lỗi 3) |
| Viết báo cáo | `Write recon-report.md` | Đạt |
| Kết thúc | `prove_goal` | Task `done` |
| Đăng lên giao diện | `reports/watch.py` | Báo cáo hiện ở trang Reports |

Bước cuối được kiểm bằng cách chép báo cáo thử vào thư mục task của bản chính, sau đó đã xóa.

## 5. Vấn đề còn lại (chưa sửa)

| Mức | Vấn đề | Đề xuất |
|---|---|---|
| Cao | `start.bat` không chạy `reports/watch.py`, nên báo cáo mới **không tự lên** trang Reports | Chạy kèm `python reports/watch.py`, hoặc thêm vào `start.bat` |
| Trung bình | Công cụ `Bash` của agent chạy PowerShell: `&&` lỗi, `curl` là bí danh khác. Dữ liệu cũ có 364/4197 lệnh lỗi cú pháp PowerShell (~9%) | Ghi rõ trong prompt/skill rằng môi trường là PowerShell, dùng `curl.exe` |
| Trung bình | Skill `api-recon`, `google-dork-pii` gọi `python3` | Đổi thành `python` khi chạy trên Windows |
| Trung bình | LLM lỗi nhưng task chỉ hiện `timeout`; nguyên nhân 403 chỉ thấy trong log | Hiển thị lỗi LLM trên trang task |
| Thấp | Không còn công cụ cho agent ghi bug mới; trang Bugs chỉ có dữ liệu cũ | Quyết định có khôi phục hay không |

## 6. Phạm vi chưa kiểm tra

- Chạy task với LLM thật (bị chặn bởi lỗi 403).
- Chat với agent, tải file, phê duyệt lệnh, thông báo ra kênh ngoài, MCP, ghi traffic, tìm kiếm web.
- `start.bat`, Docker image và bản build tĩnh của giao diện.
- Mười chín skill còn lại khi chạy thật.

## 7. Trạng thái sau kiểm tra

- Dữ liệu thật giữ nguyên: 7 task, 26 bug. Task thử #8 đã xóa; database tạm đã gỡ.
- Backend đã build lại với 3 bản sửa đầu. Ứng dụng đang chạy ở chế độ **tắt đăng nhập**, chỉ nghe trên `127.0.0.1`.
- Các thay đổi **chưa đưa lên GitHub**.
