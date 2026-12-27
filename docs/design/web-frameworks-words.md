# Framework pages: words

This note owns the fixed words of the [framework pages](web-frameworks.md) per
field, gap kind and state. Words for empty, weak and withheld results are in
[states](web-frameworks-states.md). Words for text blocks are in
[framework text](web-frameworks-text.md).

Two words are fixed across all framework pages:

- **"phiên bản"** is a version of a framework, and nothing else. It is the word
  readers use for these products. The site's data release is "bản dữ liệu", so
  the two never share a word on a page.
- **"mã mục"** / "item number" is a citation such as `2.1.1` or `A.5.1`. "Số
  hiệu" stays for legal documents, whose numbers it names.

| Field or state                                | vi                                                                                  | en                                                                                         |
| --------------------------------------------- | ----------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------ |
| `access: free`                                | Đọc tự do                                                                           | Free to read                                                                               |
| `access: licensed`                            | Cần cấp quyền                                                                       | Access required                                                                            |
| `readable: true`                              | Bạn đọc được                                                                        | You can read this                                                                          |
| `readable: false`                             | Bạn chưa được cấp quyền                                                             | You do not have access                                                                     |
| `access_unavailable`                          | Tạm thời chưa kiểm tra được quyền đọc; trang đang hiện phần đọc tự do.              | Access could not be checked right now; this shows the free part.                           |
| counts, by part, zero mapping counts left out | {n} mục kiểm soát · {n} liên kết đã xác định đích · {n} liên kết chưa xác định đích | {n} controls · {n} resolved mappings · {n} unresolved mappings; "1 control", "1 mapping"   |
| relation                                      | tương đương, là một phần của, bao gồm, giao với, liên quan, chuyển sang, gộp vào    | equivalent to, subset of, superset of, intersects, related to, moved to, incorporated into |
| law end                                       | Quy định pháp luật                                                                  | Legal provision                                                                            |
| this page's end                               | mục kiểm soát này                                                                   | this control                                                                               |

| Gap kind                                                     | vi                                            | en                                     |
| ------------------------------------------------------------ | --------------------------------------------- | -------------------------------------- |
| `mapping_unresolved`                                         | Liên kết chưa xác định đích                   | Mapping target not resolved            |
| `mapping_dropped`                                            | Liên kết không đưa vào bản dữ liệu            | Mapping left out of the release        |
| `title_missing`                                              | Chưa có tên do Tra Chuẩn đặt                  | No Tra Chuẩn title yet                 |
| `ocr_blocked`                                                | Nhận dạng ký tự chưa đạt                      | Character recognition did not pass     |
| `ocr_flagged`                                                | Nhận dạng ký tự đang được xem xét             | Character recognition under review     |
| `text_incomplete`                                            | Nội dung chưa đầy đủ                          | Text incomplete                        |
| `chunk_omission`                                             | Một phần nội dung không được đưa vào tìm kiếm | Part of the text is not searchable     |
| `embedding_input_too_long`, `embedding_input_bytes_exceeded` | Một phần nội dung quá dài để đưa vào tìm kiếm | Part of the text is too long to search |
| any other kind                                               | the kind code as served                       | the kind code as served                |

| State                                                                                                      | vi                                                                    | en                                                           |
| ---------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------- | ------------------------------------------------------------ |
| item `unit_too_large`                                                                                      | Một phần của mục này quá lớn để hiển thị.                             | Part of this item is too large to show.                      |
| item `invalid_item`                                                                                        | Không đọc được mục này.                                               | This item could not be read.                                 |
| item `text_unavailable`, any unknown item error                                                            | Dữ liệu của mục này có lỗi nên không hiện được phần nội dung còn lại. | A fault in this item's data prevents showing the rest of it. |
| read page reload after `invalid_next` or `release_expired`                                                 | Dữ liệu đã được cập nhật; trang hiện lại từ đầu.                      | The data was updated; the page starts again from the top.    |
| `cursor_expired` or `release_expired` on "Xem thêm" (search and gaps), once the automatic restart succeeds | Danh sách đã được tải lại từ đầu.                                     | The list was reloaded from the top.                          |
| `invalid_handle`, `not_found`                                                                              | the fixed 404                                                         | the fixed 404                                                |
| `unavailable`, `rate_limited`                                                                              | the existing messages of those codes                                  | the existing messages of those codes                         |

| Kind (`kind`)                                | vi                                                                 | en                                     |
| -------------------------------------------- | ------------------------------------------------------------------ | -------------------------------------- |
| `section`                                    | Mục                                                                | Section                                |
| `domain`, `family`                           | Lĩnh vực, Nhóm                                                     | Domain, Family                         |
| `function`, `category`, `subcategory`        | Chức năng, Hạng mục, Hạng mục con                                  | Function, Category, Subcategory        |
| `clause`, `amendment`                        | Điều khoản, Sửa đổi                                                | Clause, Amendment                      |
| `control`, `enhancement`, `annex-control`    | Biện pháp kiểm soát, Biện pháp tăng cường, Biện pháp trong phụ lục | Control, Enhancement, Annex control    |
| `safeguard`, `recommendation`, `requirement` | Biện pháp bảo vệ, Khuyến nghị, Yêu cầu                             | Safeguard, Recommendation, Requirement |
| `objective`, `practice`                      | Mục tiêu, Thực hành                                                | Objective, Practice                    |
| `criterion`, `point-of-focus`                | Tiêu chí, Điểm trọng tâm                                           | Criterion, Point of focus              |

| Other field                    | vi                                                   | en                                                         |
| ------------------------------ | ---------------------------------------------------- | ---------------------------------------------------------- |
| `status: active`               | not shown: it is the normal state                    | not shown                                                  |
| `status: withdrawn`            | Đã rút                                               | Withdrawn                                                  |
| lineage `supersedes`, `amends` | Thay thế, Sửa đổi                                    | Supersedes, Amends                                         |
| source `structured`            | Dữ liệu có cấu trúc                                  | Structured data                                            |
| source `pdf_text`              | Chữ trong tệp PDF                                    | Text in the PDF file                                       |
| source `ocr`                   | Nhận dạng ký tự từ bản quét                          | Character recognition from a scan                          |
| source `ocr_agent_corrected`   | Nhận dạng ký tự từ bản quét, có sửa sau khi kiểm tra | Character recognition from a scan, corrected after a check |
| `lookup: true` on a hit        | Khớp mã mục                                          | Item number match                                          |
| mapping count on a hit         | {n} liên kết                                         | {n} mappings, 1 mapping                                    |

Names, publishers, versions, citations, our titles, kinds without a label,
statuses without a label, source names and gap details are data: shown as
served, never translated or rewritten. Citations and handles use Roboto Mono.
The site's own sentences follow [web voice](web-voice.md) and never claim more
than the response states. `access_unavailable` is a notice, not an error page.
`retrieval_recipe_status` is not shown.
