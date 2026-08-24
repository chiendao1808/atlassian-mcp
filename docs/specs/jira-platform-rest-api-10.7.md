# Jira Data Center 10.7.4 — Jira Platform REST API

## 1. Phạm vi

Target: **Jira Data Center 10.7.4** — latest stable release của line **10.7.x**

Compatibility: **Jira Data Center 10.7.0 – 10.7.4**

REST reference: **Atlassian Jira Data Center REST API `v10007`**

Base URL:

```text
https://{jira-host}
```

Namespace:

```text
/rest/api/2
```

Authentication khuyến nghị cho backend integration:

```http
Authorization: Bearer <PERSONAL_ACCESS_TOKEN>
Accept: application/json
Content-Type: application/json
```

Quy ước:

- `{issueIdOrKey}`: issue ID hoặc issue key, ví dụ `10001`, `PROJ-123`.
- `{projectIdOrKey}`: project ID hoặc key.
- `{id}`: ID object tương ứng.
- `startAt`, `maxResults`: pagination.
- `expand`: yêu cầu Jira trả thêm phần dữ liệu bị ẩn mặc định.
- Request/response dùng Jira Data Center REST API v2, **không phải** Jira Cloud API v3/ADF.

### Quy ước đọc schema

- **R (Required)**: bắt buộc phải gửi cho operation đó.
- **O (Optional)**: tùy chọn trong request hoặc có thể vắng mặt trong response tùy permission/configuration/`expand`.
- **RO (Read-only)**: do Jira sinh/trả về; không nên gửi khi create/update trừ khi endpoint chính thức yêu cầu.
- **RW (Read/Write)**: có thể đọc và có thể được update nếu endpoint/permission cho phép.
- Với `fields` của Issue, Jira **không có một schema JSON cố định**: field khả dụng phụ thuộc project, issue type, field configuration, screen và custom fields của từng Jira instance. Phải discovery bằng `createmeta`/`editmeta`/`field` trước khi build request động.
- Ví dụ JSON là **concrete example** để dễ implement; không phải mọi field trong ví dụ đều bắt buộc.
- Hai cột `Request Structure` / `Response Structure` dùng **JSON Schema-like**. Chú thích field nằm trong `description`; field bắt buộc nằm trong `required`; field do Jira sinh dùng `readOnly: true`.
- Nested object dùng `$ref` dạng `#schema-<name>` trỏ tới anchor tương ứng trong mục **Reusable Schemas** của cùng file. Ví dụ: `{"$ref":"#schema-userbean"}`.


## 2. Issue

| Tên | Chức năng | Endpoint | Params chi tiết | Request Structure | Request Example | Response Structure | Response Example |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Create Issue | Tạo issue hoặc sub-task | `POST /rest/api/2/issue` | **Query** <code>updateHistory</code> — <code>boolean</code> — **O** — Nếu `true`, issue vừa tạo được đưa vào lịch sử issue gần đây của user. | <pre><code class="language-json">{&#10;  &quot;type&quot;: &quot;object&quot;,&#10;  &quot;properties&quot;: {&#10;    &quot;fields&quot;: {&#10;      &quot;type&quot;: &quot;object&quot;,&#10;      &quot;additionalProperties&quot;: {},&#10;      &quot;description&quot;: &quot;Các field để tạo issue. Tập field hợp lệ phụ thuộc create screen/configuration. Thông thường phải có `project`, `summary`, `issuetype`; các field bắt buộc khác phải lấy từ create metadata.&quot;&#10;    },&#10;    &quot;update&quot;: {&#10;      &quot;type&quot;: &quot;object&quot;,&#10;      &quot;description&quot;: &quot;Các update operation theo field, ví dụ `add`, `set`, `remove`; dùng khi cần operation semantics thay vì set trực tiếp.&quot;&#10;    },&#10;    &quot;transition&quot;: {&#10;      &quot;$ref&quot;: &quot;#schema-transitionbean&quot;,&#10;      &quot;description&quot;: &quot;Thực hiện transition ngay trong create nếu workflow/operation hỗ trợ.&quot;&#10;    },&#10;    &quot;properties&quot;: {&#10;      &quot;type&quot;: &quot;array&quot;,&#10;      &quot;items&quot;: {&#10;        &quot;$ref&quot;: &quot;#schema-entitypropertybean&quot;&#10;      },&#10;      &quot;description&quot;: &quot;Entity properties gắn vào issue khi tạo. Mỗi phần tử gồm `key` và JSON `value`.&quot;&#10;    },&#10;    &quot;historyMetadata&quot;: {&#10;      &quot;$ref&quot;: &quot;#schema-historymetadata&quot;,&#10;      &quot;description&quot;: &quot;Metadata tùy chọn mô tả actor/cause/generator của thay đổi cho audit/history.&quot;&#10;    }&#10;  },&#10;  &quot;required&quot;: [&#10;    &quot;fields&quot;&#10;  ]&#10;}</code></pre> | <code>{"fields":{"project":{"key":"PROJ"},"summary":"Không đăng nhập được","description":"Lỗi xuất hiện sau khi deploy","issuetype":{"name":"Bug"},"priority":{"name":"High"},"labels":["api","backend"],"customfield_10500":"CUST-001"}}</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 201,&#10;  &quot;body&quot;: {&#10;    &quot;$ref&quot;: &quot;#schema-issuecreateresponse&quot;&#10;  }&#10;}</code></pre> | <code>{"id":"12345","key":"PROJ-101","self":"https://jira.example.com/rest/api/2/issue/12345"}</code> |
| Bulk Create Issues | Tạo nhiều issue trong một request | `POST /rest/api/2/issue/bulk` | — Không có path/query parameter. | <pre><code class="language-json">{&#10;  &quot;type&quot;: &quot;object&quot;,&#10;  &quot;properties&quot;: {&#10;    &quot;issueUpdates&quot;: {&#10;      &quot;type&quot;: &quot;array&quot;,&#10;      &quot;items&quot;: {&#10;        &quot;$ref&quot;: &quot;#schema-issueupdatebean&quot;&#10;      },&#10;      &quot;description&quot;: &quot;Danh sách create payload; mỗi phần tử có cùng structure với Create Issue (`fields`, `update`, `transition`, `properties`, `historyMetadata`).&quot;&#10;    }&#10;  },&#10;  &quot;required&quot;: [&#10;    &quot;issueUpdates&quot;&#10;  ]&#10;}</code></pre> | <code>{"issueUpdates":[{"fields":{"project":{"key":"PROJ"},"summary":"Task 1","issuetype":{"name":"Task"}}},{"fields":{"project":{"key":"PROJ"},"summary":"Bug 1","issuetype":{"name":"Bug"}}}]}</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 201,&#10;  &quot;body&quot;: {&#10;    &quot;$ref&quot;: &quot;#schema-issuescreateresponse&quot;&#10;  }&#10;}</code></pre> | <code>{"issues":[{"id":"12345","key":"PROJ-101","self":"https://jira.example.com/rest/api/2/issue/12345"}],"errors":[{"failedElementNumber":1,"status":400,"elementErrors":{"errorMessages":[],"errors":{"summary":"You must specify a summary of the issue."}}}]}</code> |
| Get Issue | Đọc chi tiết một issue | `GET /rest/api/2/issue/{issueIdOrKey}` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key.<br>**Query** <code>fields</code> — <code>string</code> — **O** — Danh sách field cần trả. Mặc định `*all`; có thể dùng `*navigable`, danh sách CSV và prefix `-` để loại field.<br>**Query** <code>expand</code> — <code>string</code> — **O** — Các expansion như `renderedFields`, `names`, `schema`, `transitions`, `operations`, `editmeta`, `changelog`, `versionedRepresentations`.<br>**Query** <code>updateHistory</code> — <code>string/boolean</code> — **O** — Nếu true, cập nhật lịch sử issue gần đây.<br>**Query** <code>properties</code> — <code>string</code> — **O** — Danh sách issue property cần trả; mặc định không trả properties. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/issue/PROJ-123?fields=summary,status,assignee,priority&expand=names,schema</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;$ref&quot;: &quot;#schema-issuebean&quot;&#10;  }&#10;}</code></pre> | <code>{"id":"12345","key":"PROJ-123","self":"https://jira.example.com/rest/api/2/issue/12345","fields":{"summary":"Không đăng nhập được","status":{"id":"3","name":"In Progress"},"priority":{"id":"2","name":"High"},"assignee":{"name":"john.doe","displayName":"John Doe","active":true}}}</code> |
| Update Issue | Cập nhật field/operation của issue | `PUT /rest/api/2/issue/{issueIdOrKey}` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key.<br>**Query** <code>notifyUsers</code> — <code>string/boolean</code> — **O** — Điều khiển notification; còn phụ thuộc permission/configuration Jira. | <pre><code class="language-json">{&#10;  &quot;type&quot;: &quot;object&quot;,&#10;  &quot;properties&quot;: {&#10;    &quot;fields&quot;: {&#10;      &quot;type&quot;: &quot;object&quot;,&#10;      &quot;additionalProperties&quot;: {},&#10;      &quot;description&quot;: &quot;Set trực tiếp giá trị field.&quot;&#10;    },&#10;    &quot;update&quot;: {&#10;      &quot;type&quot;: &quot;object&quot;,&#10;      &quot;additionalProperties&quot;: {&#10;        &quot;type&quot;: &quot;array&quot;,&#10;        &quot;items&quot;: {&#10;          &quot;$ref&quot;: &quot;#schema-fieldoperation&quot;&#10;        }&#10;      },&#10;      &quot;description&quot;: &quot;Update theo operation. Ví dụ `labels:[{\&quot;add\&quot;:\&quot;urgent\&quot;}]`.&quot;&#10;    },&#10;    &quot;transition&quot;: {&#10;      &quot;$ref&quot;: &quot;#schema-transitionbean&quot;,&#10;      &quot;description&quot;: &quot;Transition kèm update nếu operation cho phép.&quot;&#10;    },&#10;    &quot;properties&quot;: {&#10;      &quot;type&quot;: &quot;array&quot;,&#10;      &quot;items&quot;: {&#10;        &quot;$ref&quot;: &quot;#schema-entitypropertybean&quot;&#10;      },&#10;      &quot;description&quot;: &quot;Issue properties cần set.&quot;&#10;    },&#10;    &quot;historyMetadata&quot;: {&#10;      &quot;$ref&quot;: &quot;#schema-historymetadata&quot;,&#10;      &quot;description&quot;: &quot;Audit/history metadata.&quot;&#10;    }&#10;  }&#10;}</code></pre> | <code>{"fields":{"summary":"Updated summary","priority":{"name":"Highest"},"labels":["backend","integration"]},"update":{"components":[{"add":{"name":"API"}}]}}</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 204,&#10;  &quot;body&quot;: null&#10;}</code></pre> | <code>204 No Content</code> |
| Delete Issue | Xóa issue | `DELETE /rest/api/2/issue/{issueIdOrKey}` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key.<br>**Query** <code>deleteSubtasks</code> — <code>string/boolean</code> — **O** — Nếu issue có sub-task, đặt `true` để xóa cả subtasks; nếu không Jira có thể trả `400`. | <pre><code class="language-json">null</code></pre> | <code>DELETE /rest/api/2/issue/PROJ-123?deleteSubtasks=true</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 204,&#10;  &quot;body&quot;: null&#10;}</code></pre> | <code>204 No Content</code> |
| Assign Issue | Gán assignee | `PUT /rest/api/2/issue/{issueIdOrKey}/assignee` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key. | <pre><code class="language-json">{&#10;  &quot;$ref&quot;: &quot;#schema-userbean&quot;&#10;}</code></pre> | <code>{"name":"john.doe"}</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 204,&#10;  &quot;body&quot;: null&#10;}</code></pre> | <code>204 No Content</code> |
| Archive Issue | Archive một issue | `PUT /rest/api/2/issue/{issueIdOrKey}/archive` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key.<br>**Query** <code>notifyUsers</code> — <code>string/boolean</code> — **O** — Điều khiển notification. | <pre><code class="language-json">null</code></pre> | <code>PUT /rest/api/2/issue/PROJ-123/archive</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 204,&#10;  &quot;body&quot;: null&#10;}</code></pre> | <code>204 No Content</code> |
| Restore Issue | Khôi phục issue đã archive | `PUT /rest/api/2/issue/{issueIdOrKey}/restore` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key.<br>**Query** <code>notifyUsers</code> — <code>string/boolean</code> — **O** — Điều khiển notification. | <pre><code class="language-json">null</code></pre> | <code>PUT /rest/api/2/issue/PROJ-123/restore</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 204,&#10;  &quot;body&quot;: null&#10;}</code></pre> | <code>204 No Content</code> |
| Get Edit Metadata | Lấy metadata field có thể edit cho issue hiện tại | `GET /rest/api/2/issue/{issueIdOrKey}/editmeta` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/issue/PROJ-123/editmeta</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;$ref&quot;: &quot;#schema-editmetabean&quot;&#10;  }&#10;}</code></pre> | <code>{"fields":{"summary":{"required":true,"schema":{"type":"string","system":"summary"},"name":"Summary","fieldId":"summary","operations":["set"]},"priority":{"required":false,"schema":{"type":"priority","system":"priority"},"name":"Priority","fieldId":"priority","operations":["set"],"allowedValues":[{"id":"2","name":"High"}]}}}</code> |
| Get Issue Types for Create | Lấy issue type có thể create trong project | `GET /rest/api/2/issue/createmeta/{projectIdOrKey}/issuetypes` | **Path** <code>projectIdOrKey</code> — <code>string</code> — **R** — Project ID/key.<br>**Query** <code>startAt</code> — <code>integer</code> — **O** — Offset.<br>**Query** <code>maxResults</code> — <code>integer</code> — **O** — Page size. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/issue/createmeta/PROJ/issuetypes?startAt=0&maxResults=50</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {&#10;      &quot;startAt&quot;: {&#10;        &quot;type&quot;: &quot;integer&quot;,&#10;        &quot;description&quot;: &quot;Offset trang hiện tại.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;maxResults&quot;: {&#10;        &quot;type&quot;: &quot;integer&quot;,&#10;        &quot;description&quot;: &quot;Page size thực tế.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;total&quot;: {&#10;        &quot;type&quot;: &quot;integer&quot;,&#10;        &quot;description&quot;: &quot;Tổng số issue types nếu được tính.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;isLast&quot;: {&#10;        &quot;type&quot;: &quot;boolean&quot;,&#10;        &quot;description&quot;: &quot;Có phải trang cuối.&quot;&#10;      },&#10;      &quot;values&quot;: {&#10;        &quot;type&quot;: &quot;array&quot;,&#10;        &quot;items&quot;: {&#10;          &quot;$ref&quot;: &quot;#schema-issuetypebean&quot;&#10;        },&#10;        &quot;description&quot;: &quot;Issue types có thể tạo; mỗi item gồm `self`, `id`, `description`, `iconUrl`, `name`, `subtask`, `avatarId` nếu có.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      }&#10;    }&#10;  }&#10;}</code></pre> | <code>{"startAt":0,"maxResults":50,"total":2,"isLast":true,"values":[{"id":"10001","name":"Task","description":"A task","subtask":false,"self":"https://jira.example.com/rest/api/2/issuetype/10001"},{"id":"10002","name":"Bug","description":"A problem","subtask":false,"self":"https://jira.example.com/rest/api/2/issuetype/10002"}]}</code> |
| Get Create Fields | Lấy field metadata cho project + issue type khi create | `GET /rest/api/2/issue/createmeta/{projectIdOrKey}/issuetypes/{issueTypeId}` | **Path** <code>projectIdOrKey</code> — <code>string</code> — **R** — Project ID/key.<br>**Path** <code>issueTypeId</code> — <code>string</code> — **R** — Issue type ID.<br>**Query** <code>startAt</code> — <code>integer</code> — **O** — Offset nếu endpoint trả paged field list.<br>**Query** <code>maxResults</code> — <code>integer</code> — **O** — Page size. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/issue/createmeta/PROJ/issuetypes/10002</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {&#10;      &quot;startAt&quot;: {&#10;        &quot;type&quot;: &quot;integer&quot;,&#10;        &quot;description&quot;: &quot;Offset trang hiện tại.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;maxResults&quot;: {&#10;        &quot;type&quot;: &quot;integer&quot;,&#10;        &quot;description&quot;: &quot;Page size.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;total&quot;: {&#10;        &quot;type&quot;: &quot;integer&quot;,&#10;        &quot;description&quot;: &quot;Tổng số fields.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;isLast&quot;: {&#10;        &quot;type&quot;: &quot;boolean&quot;,&#10;        &quot;description&quot;: &quot;Có phải trang cuối.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;values&quot;: {&#10;        &quot;type&quot;: &quot;array&quot;,&#10;        &quot;items&quot;: {&#10;          &quot;$ref&quot;: &quot;#schema-fieldmetabean&quot;&#10;        },&#10;        &quot;description&quot;: &quot;Create field metadata.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      }&#10;    }&#10;  }&#10;}</code></pre> | <code>{"maxResults":5,"startAt":0,"total":11,"isLast":false,"values":[{"required":true,"schema":{"type":"string","system":"summary"},"name":"Summary","fieldId":"summary","hasDefaultValue":false,"operations":["set"]},{"required":false,"schema":{"type":"priority","system":"priority"},"name":"Priority","fieldId":"priority","hasDefaultValue":true,"operations":["set"],"allowedValues":[{"id":"2","name":"High"}],"defaultValue":{"id":"3","name":"Medium"}}]}</code> |

## 3. Search / JQL

| Tên | Chức năng | Endpoint | Params chi tiết | Request Structure | Request Example | Response Structure | Response Example |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Search Issues — GET | Search issue bằng JQL trong query string | `GET /rest/api/2/search` | **Query** <code>jql</code> — <code>string</code> — **O** — JQL query.<br>**Query** <code>startAt</code> — <code>integer</code> — **O** — Offset.<br>**Query** <code>maxResults</code> — <code>integer</code> — **O** — Page size.<br>**Query** <code>fields</code> — <code>string/list</code> — **O** — Fields cần trả; hỗ trợ `*all`, `*navigable`, danh sách hoặc loại field.<br>**Query** <code>expand</code> — <code>string/list</code> — **O** — Expansion.<br>**Query** <code>validateQuery</code> — <code>boolean</code> — **O** — Có validate JQL trước khi execute. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/search?jql=project=PROJ%20AND%20status!=Done&startAt=0&maxResults=50&fields=summary,status,assignee</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;$ref&quot;: &quot;#schema-searchresultsbean&quot;&#10;  }&#10;}</code></pre> | <code>{"startAt":0,"maxResults":50,"total":1,"issues":[{"id":"10001","key":"PROJ-1","fields":{"summary":"Fix login","status":{"id":"1","name":"Open"},"assignee":{"name":"john.doe"}}}]}</code> |
| Search Issues — POST | Search issue bằng JQL trong body, phù hợp query dài | `POST /rest/api/2/search` | — Không có path/query parameter. | <pre><code class="language-json">{&#10;  &quot;type&quot;: &quot;object&quot;,&#10;  &quot;properties&quot;: {&#10;    &quot;jql&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;JQL query.&quot;&#10;    },&#10;    &quot;startAt&quot;: {&#10;      &quot;type&quot;: &quot;integer&quot;,&#10;      &quot;description&quot;: &quot;Offset.&quot;&#10;    },&#10;    &quot;maxResults&quot;: {&#10;      &quot;type&quot;: &quot;integer&quot;,&#10;      &quot;description&quot;: &quot;Page size.&quot;&#10;    },&#10;    &quot;fields&quot;: {&#10;      &quot;type&quot;: &quot;array&quot;,&#10;      &quot;items&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;&#10;      },&#10;      &quot;description&quot;: &quot;Fields cần trả.&quot;&#10;    },&#10;    &quot;expand&quot;: {&#10;      &quot;type&quot;: &quot;array&quot;,&#10;      &quot;items&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;&#10;      },&#10;      &quot;description&quot;: &quot;Expansion.&quot;&#10;    },&#10;    &quot;validateQuery&quot;: {&#10;      &quot;type&quot;: &quot;boolean&quot;,&#10;      &quot;description&quot;: &quot;Validate JQL.&quot;&#10;    }&#10;  }&#10;}</code></pre> | <code>{"jql":"project = PROJ AND updated >= -7d ORDER BY updated DESC","startAt":0,"maxResults":50,"fields":["summary","status","assignee","updated"],"expand":["names"],"validateQuery":true}</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;$ref&quot;: &quot;#schema-searchresultsbean&quot;&#10;  }&#10;}</code></pre> | <code>{"expand":"names","startAt":0,"maxResults":50,"total":2,"issues":[{"id":"10001","key":"PROJ-1","fields":{"summary":"Fix login"}},{"id":"10002","key":"PROJ-2","fields":{"summary":"Add audit log"}}]}</code> |
| Search With Changelog | Search và expand changelog | `GET/POST /rest/api/2/search` | **Query/body** <code>expand</code> — <code>string/array<string></code> — **R for this use case** — Bao gồm `changelog`. Các params khác giống Search GET/POST. | <pre><code class="language-json">{&#10;  &quot;type&quot;: &quot;object&quot;,&#10;  &quot;properties&quot;: {&#10;    &quot;jql&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;JQL khi dùng POST.&quot;&#10;    },&#10;    &quot;expand&quot;: {&#10;      &quot;type&quot;: &quot;array&quot;,&#10;      &quot;items&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;&#10;      },&#10;      &quot;description&quot;: &quot;Gồm `changelog`.&quot;&#10;    },&#10;    &quot;fields&quot;: {&#10;      &quot;type&quot;: &quot;array&quot;,&#10;      &quot;items&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;&#10;      },&#10;      &quot;description&quot;: &quot;Fields.&quot;&#10;    },&#10;    &quot;startAt&quot;: {&#10;      &quot;type&quot;: &quot;integer&quot;,&#10;      &quot;description&quot;: &quot;Offset.&quot;&#10;    },&#10;    &quot;maxResults&quot;: {&#10;      &quot;type&quot;: &quot;integer&quot;,&#10;      &quot;description&quot;: &quot;Page size.&quot;&#10;    }&#10;  },&#10;  &quot;required&quot;: [&#10;    &quot;expand&quot;&#10;  ]&#10;}</code></pre> | <code>{"jql":"project = PROJ","maxResults":20,"expand":["changelog"],"fields":["summary","status"]}</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;$ref&quot;: &quot;#schema-searchresultsbean&quot;&#10;  }&#10;}</code></pre> | <code>{"startAt":0,"maxResults":20,"total":1,"issues":[{"id":"10001","key":"PROJ-1","fields":{"summary":"Fix login"},"changelog":{"histories":[{"id":"20001","created":"2026-08-21T10:00:00.000+0700","items":[{"field":"status","fromString":"Open","toString":"In Progress"}]}]}}]}</code> |

## 4. Issue Transition / Workflow Execution

| Tên | Chức năng | Endpoint | Params chi tiết | Request Structure | Request Example | Response Structure | Response Example |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Get Available Transitions | Lấy transition user hiện tại có thể thực hiện | `GET /rest/api/2/issue/{issueIdOrKey}/transitions` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key.<br>**Query** <code>transitionId</code> — <code>string</code> — **O** — Chỉ lấy một transition ID nếu cần.<br>**Query** <code>expand</code> — <code>string</code> — **O** — Dùng `transitions.fields` để lấy field metadata của transition screen. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/issue/PROJ-123/transitions?expand=transitions.fields</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {&#10;      &quot;transitions&quot;: {&#10;        &quot;type&quot;: &quot;array&quot;,&#10;        &quot;items&quot;: {&#10;          &quot;$ref&quot;: &quot;#schema-transitionbean&quot;&#10;        },&#10;        &quot;description&quot;: &quot;Danh sách transition.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      }&#10;    }&#10;  }&#10;}</code></pre> | <code>{"transitions":[{"id":"31","name":"In Progress","to":{"id":"3","name":"In Progress"},"fields":{}},{"id":"41","name":"Resolve Issue","to":{"id":"5","name":"Resolved"},"fields":{"resolution":{"required":true,"name":"Resolution","operations":["set"]}}}]}</code> |
| Perform Transition | Thực hiện workflow transition | `POST /rest/api/2/issue/{issueIdOrKey}/transitions` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key. | <pre><code class="language-json">{&#10;  &quot;type&quot;: &quot;object&quot;,&#10;  &quot;properties&quot;: {&#10;    &quot;transition&quot;: {&#10;      &quot;$ref&quot;: &quot;#schema-transitionbean&quot;,&#10;      &quot;description&quot;: &quot;Tối thiểu gửi `transition.id`.&quot;&#10;    },&#10;    &quot;fields&quot;: {&#10;      &quot;type&quot;: &quot;object&quot;,&#10;      &quot;additionalProperties&quot;: {},&#10;      &quot;description&quot;: &quot;Set field required/allowed trên transition screen.&quot;&#10;    },&#10;    &quot;update&quot;: {&#10;      &quot;type&quot;: &quot;object&quot;,&#10;      &quot;description&quot;: &quot;Field operations; có thể add comment.&quot;&#10;    },&#10;    &quot;properties&quot;: {&#10;      &quot;type&quot;: &quot;array&quot;,&#10;      &quot;items&quot;: {&#10;        &quot;$ref&quot;: &quot;#schema-entitypropertybean&quot;&#10;      },&#10;      &quot;description&quot;: &quot;Entity properties.&quot;&#10;    },&#10;    &quot;historyMetadata&quot;: {&#10;      &quot;$ref&quot;: &quot;#schema-historymetadata&quot;,&#10;      &quot;description&quot;: &quot;Audit metadata.&quot;&#10;    }&#10;  },&#10;  &quot;required&quot;: [&#10;    &quot;transition&quot;&#10;  ]&#10;}</code></pre> | <code>{"transition":{"id":"41"},"fields":{"resolution":{"name":"Fixed"}},"update":{"comment":[{"add":{"body":"Resolved by automated process"}}]}}</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 204,&#10;  &quot;body&quot;: null&#10;}</code></pre> | <code>204 No Content</code> |

## 5. Comment

| Tên | Chức năng | Endpoint | Params chi tiết | Request Structure | Request Example | Response Structure | Response Example |
| --- | --- | --- | --- | --- | --- | --- | --- |
| List Comments | Lấy comments của issue | `GET /rest/api/2/issue/{issueIdOrKey}/comment` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key.<br>**Query** <code>startAt</code> — <code>string/integer</code> — **O** — Offset.<br>**Query** <code>maxResults</code> — <code>string/integer</code> — **O** — Page size.<br>**Query** <code>orderBy</code> — <code>string</code> — **O** — Ordering, ví dụ `created` hoặc `-created` tùy supported syntax.<br>**Query** <code>expand</code> — <code>string</code> — **O** — Expansion. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/issue/PROJ-123/comment?startAt=0&maxResults=20&orderBy=-created</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {&#10;      &quot;startAt&quot;: {&#10;        &quot;type&quot;: &quot;integer&quot;,&#10;        &quot;description&quot;: &quot;Offset.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;maxResults&quot;: {&#10;        &quot;type&quot;: &quot;integer&quot;,&#10;        &quot;description&quot;: &quot;Page size.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;total&quot;: {&#10;        &quot;type&quot;: &quot;integer&quot;,&#10;        &quot;description&quot;: &quot;Tổng comments.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;comments&quot;: {&#10;        &quot;type&quot;: &quot;array&quot;,&#10;        &quot;items&quot;: {&#10;          &quot;$ref&quot;: &quot;#schema-commentbean&quot;&#10;        },&#10;        &quot;description&quot;: &quot;Danh sách comment; CommentBean field xem §15.5.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      }&#10;    }&#10;  }&#10;}</code></pre> | <code>{"startAt":0,"maxResults":20,"total":1,"comments":[{"id":"10010","body":"Đang điều tra","author":{"name":"john.doe","displayName":"John Doe","active":true},"created":"2026-08-21T10:00:00.000+0700","updated":"2026-08-21T10:00:00.000+0700"}]}</code> |
| Add Comment | Thêm comment | `POST /rest/api/2/issue/{issueIdOrKey}/comment` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key.<br>**Query** <code>expand</code> — <code>string</code> — **O** — Expansion response. | <pre><code class="language-json">{&#10;  &quot;type&quot;: &quot;object&quot;,&#10;  &quot;properties&quot;: {&#10;    &quot;body&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Nội dung comment.&quot;&#10;    },&#10;    &quot;visibility&quot;: {&#10;      &quot;$ref&quot;: &quot;#schema-visibilitybean&quot;,&#10;      &quot;description&quot;: &quot;Giới hạn role/group.&quot;&#10;    },&#10;    &quot;properties&quot;: {&#10;      &quot;type&quot;: &quot;array&quot;,&#10;      &quot;items&quot;: {&#10;        &quot;$ref&quot;: &quot;#schema-entitypropertybean&quot;&#10;      },&#10;      &quot;description&quot;: &quot;Properties nếu cần.&quot;&#10;    },&#10;    &quot;author/updateAuthor/id/self/created/updated&quot;: {&#10;      &quot;description&quot;: &quot;Có trong CommentBean schema nhưng không nên gửi khi create.&quot;,&#10;      &quot;readOnly&quot;: true&#10;    }&#10;  },&#10;  &quot;required&quot;: [&#10;    &quot;body&quot;&#10;  ]&#10;}</code></pre> | <code>{"body":"Deployment completed successfully.","visibility":{"type":"role","value":"Developers"}}</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 201,&#10;  &quot;body&quot;: {&#10;    &quot;$ref&quot;: &quot;#schema-commentbean&quot;&#10;  }&#10;}</code></pre> | <code>{"id":"10011","self":"https://jira.example.com/rest/api/2/issue/PROJ-123/comment/10011","author":{"name":"integration-user","displayName":"Integration User","active":true},"body":"Deployment completed successfully.","created":"2026-08-21T11:00:00.000+0700","updated":"2026-08-21T11:00:00.000+0700","visibility":{"type":"role","value":"Developers"}}</code> |
| Get Comment | Đọc một comment | `GET /rest/api/2/issue/{issueIdOrKey}/comment/{id}` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key.<br>**Path** <code>id</code> — <code>string</code> — **R** — Comment ID.<br>**Query** <code>expand</code> — <code>string</code> — **O** — Expansion. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/issue/PROJ-123/comment/10011</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;$ref&quot;: &quot;#schema-commentbean&quot;&#10;  }&#10;}</code></pre> | <code>{"id":"10011","body":"Deployment completed successfully.","author":{"name":"integration-user","displayName":"Integration User","active":true},"created":"2026-08-21T11:00:00.000+0700","updated":"2026-08-21T11:00:00.000+0700"}</code> |
| Update Comment | Sửa comment | `PUT /rest/api/2/issue/{issueIdOrKey}/comment/{id}` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key.<br>**Path** <code>id</code> — <code>string</code> — **R** — Comment ID.<br>**Query** <code>expand</code> — <code>string</code> — **O** — Expansion. | <pre><code class="language-json">{&#10;  &quot;type&quot;: &quot;object&quot;,&#10;  &quot;properties&quot;: {&#10;    &quot;body&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Nội dung mới.&quot;&#10;    },&#10;    &quot;visibility&quot;: {&#10;      &quot;$ref&quot;: &quot;#schema-visibilitybean&quot;,&#10;      &quot;description&quot;: &quot;Visibility mới.&quot;&#10;    },&#10;    &quot;properties&quot;: {&#10;      &quot;type&quot;: &quot;array&quot;,&#10;      &quot;items&quot;: {&#10;        &quot;$ref&quot;: &quot;#schema-entitypropertybean&quot;&#10;      },&#10;      &quot;description&quot;: &quot;Properties nếu supported.&quot;&#10;    },&#10;    &quot;author/updateAuthor/id/self/created/updated&quot;: {&#10;      &quot;description&quot;: &quot;Không nên gửi.&quot;,&#10;      &quot;readOnly&quot;: true&#10;    }&#10;  }&#10;}</code></pre> | <code>{"body":"Updated deployment result.","visibility":{"type":"role","value":"Developers"}}</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;$ref&quot;: &quot;#schema-commentbean&quot;&#10;  }&#10;}</code></pre> | <code>{"id":"10011","body":"Updated deployment result.","author":{"name":"integration-user","displayName":"Integration User","active":true},"updateAuthor":{"name":"integration-user","displayName":"Integration User","active":true},"updated":"2026-08-21T11:30:00.000+0700"}</code> |
| Delete Comment | Xóa comment | `DELETE /rest/api/2/issue/{issueIdOrKey}/comment/{id}` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key.<br>**Path** <code>id</code> — <code>string</code> — **R** — Comment ID. | <pre><code class="language-json">null</code></pre> | <code>DELETE /rest/api/2/issue/PROJ-123/comment/10011</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 204,&#10;  &quot;body&quot;: null&#10;}</code></pre> | <code>204 No Content</code> |

## 6. Attachment

| Tên | Chức năng | Endpoint | Params chi tiết | Request Structure | Request Example | Response Structure | Response Example |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Attachment Capabilities | Kiểm tra attachment enabled và upload limit | `GET /rest/api/2/attachment/meta` | — Không có path/query parameter. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/attachment/meta</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {&#10;      &quot;enabled&quot;: {&#10;        &quot;type&quot;: &quot;boolean&quot;,&#10;        &quot;description&quot;: &quot;Attachment feature có bật.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;uploadLimit&quot;: {&#10;        &quot;type&quot;: &quot;integer&quot;,&#10;        &quot;description&quot;: &quot;Upload limit tính theo bytes.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      }&#10;    }&#10;  }&#10;}</code></pre> | <code>{"enabled":true,"uploadLimit":10485760}</code> |
| Upload Attachment | Upload một hoặc nhiều file | `POST /rest/api/2/issue/{issueIdOrKey}/attachments` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key.<br>**Header** <code>X-Atlassian-Token</code> — <code>string</code> — **R** — Phải là `no-check` cho multipart upload.<br>**Header** <code>Content-Type</code> — <code>multipart/form-data</code> — **R** — Multipart content type. | <pre><code class="language-json">{&#10;  &quot;contentType&quot;: &quot;multipart/form-data&quot;,&#10;  &quot;parts&quot;: {&#10;    &quot;file&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;format&quot;: &quot;binary&quot;,&#10;      &quot;required&quot;: true,&#10;      &quot;description&quot;: &quot;File part; multipart field name phải là file.&quot;&#10;    }&#10;  }&#10;}</code></pre> | <code>curl -H "Authorization: Bearer $JIRA_PAT" -H "X-Atlassian-Token: no-check" -F "file=@report.pdf" "$JIRA_BASE/rest/api/2/issue/PROJ-123/attachments"</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {}&#10;  }&#10;}</code></pre> | <code>[{"self":"https://jira.example.com/rest/api/2/attachment/10020","id":"10020","filename":"report.pdf","author":{"name":"integration-user","displayName":"Integration User","active":true},"created":"2026-08-21T12:00:00.000+0700","size":102400,"mimeType":"application/pdf","content":"https://jira.example.com/secure/attachment/10020/report.pdf"}]</code> |
| Get Attachment Metadata | Đọc metadata attachment | `GET /rest/api/2/attachment/{id}` | **Path** <code>id</code> — <code>string</code> — **R** — Attachment ID. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/attachment/10020</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;$ref&quot;: &quot;#schema-attachmentbean&quot;&#10;  }&#10;}</code></pre> | <code>{"self":"https://jira.example.com/rest/api/2/attachment/10020","id":"10020","filename":"report.pdf","author":{"name":"integration-user","displayName":"Integration User","active":true},"created":"2026-08-21T12:00:00.000+0700","size":102400,"mimeType":"application/pdf","content":"https://jira.example.com/secure/attachment/10020/report.pdf"}</code> |
| Delete Attachment | Xóa attachment | `DELETE /rest/api/2/attachment/{id}` | **Path** <code>id</code> — <code>string</code> — **R** — Attachment ID. | <pre><code class="language-json">null</code></pre> | <code>DELETE /rest/api/2/attachment/10020</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 204,&#10;  &quot;body&quot;: null&#10;}</code></pre> | <code>204 No Content</code> |

## 7. Worklog / Time Tracking

| Tên | Chức năng | Endpoint | Params chi tiết | Request Structure | Request Example | Response Structure | Response Example |
| --- | --- | --- | --- | --- | --- | --- | --- |
| List Worklogs | Lấy worklog của issue | `GET /rest/api/2/issue/{issueIdOrKey}/worklog` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/issue/PROJ-123/worklog</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {&#10;      &quot;startAt&quot;: {&#10;        &quot;type&quot;: &quot;integer&quot;,&#10;        &quot;description&quot;: &quot;Offset.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;maxResults&quot;: {&#10;        &quot;type&quot;: &quot;integer&quot;,&#10;        &quot;description&quot;: &quot;Page size.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;total&quot;: {&#10;        &quot;type&quot;: &quot;integer&quot;,&#10;        &quot;description&quot;: &quot;Tổng worklogs.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;worklogs&quot;: {&#10;        &quot;type&quot;: &quot;array&quot;,&#10;        &quot;items&quot;: {&#10;          &quot;$ref&quot;: &quot;#schema-worklogbean&quot;&#10;        },&#10;        &quot;description&quot;: &quot;Danh sách worklog; xem §15.7.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      }&#10;    }&#10;  }&#10;}</code></pre> | <code>{"startAt":0,"maxResults":20,"total":1,"worklogs":[{"id":"10030","issueId":"12345","comment":"Implementation","started":"2026-08-21T09:00:00.000+0700","timeSpent":"2h","timeSpentSeconds":7200,"author":{"name":"john.doe","displayName":"John Doe","active":true}}]}</code> |
| Add Worklog | Log work | `POST /rest/api/2/issue/{issueIdOrKey}/worklog` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key.<br>**Query** <code>adjustEstimate</code> — <code>string</code> — **O** — Cách adjust remaining estimate, ví dụ auto/new/leave/manual tùy Jira.<br>**Query** <code>newEstimate</code> — <code>string</code> — **O** — Remaining estimate mới khi dùng mode phù hợp.<br>**Query** <code>reduceBy</code> — <code>string</code> — **O** — Giảm remaining estimate theo amount. | <pre><code class="language-json">{&#10;  &quot;type&quot;: &quot;object&quot;,&#10;  &quot;properties&quot;: {&#10;    &quot;comment&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Comment.&quot;&#10;    },&#10;    &quot;started&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;format&quot;: &quot;date-time&quot;,&#10;      &quot;description&quot;: &quot;Start time.&quot;&#10;    },&#10;    &quot;timeSpent&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Duration human format; dùng một trong `timeSpent`/`timeSpentSeconds`.&quot;,&#10;      &quot;x-requiredCondition&quot;: &quot;See description&quot;&#10;    },&#10;    &quot;timeSpentSeconds&quot;: {&#10;      &quot;type&quot;: &quot;integer&quot;,&#10;      &quot;description&quot;: &quot;Duration seconds.&quot;,&#10;      &quot;x-requiredCondition&quot;: &quot;See description&quot;&#10;    },&#10;    &quot;visibility&quot;: {&#10;      &quot;$ref&quot;: &quot;#schema-visibilitybean&quot;,&#10;      &quot;description&quot;: &quot;Visibility.&quot;&#10;    },&#10;    &quot;author/updateAuthor/created/updated/id/issueId/self&quot;: {&#10;      &quot;description&quot;: &quot;Không nên gửi.&quot;,&#10;      &quot;readOnly&quot;: true&#10;    }&#10;  }&#10;}</code></pre> | <code>{"comment":"Implemented API client","started":"2026-08-21T09:00:00.000+0700","timeSpentSeconds":7200,"visibility":{"type":"role","value":"Developers"}}</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 201,&#10;  &quot;body&quot;: {&#10;    &quot;$ref&quot;: &quot;#schema-worklogbean&quot;&#10;  }&#10;}</code></pre> | <code>{"self":"https://jira.example.com/rest/api/2/issue/PROJ-123/worklog/10030","author":{"name":"john.doe","displayName":"John Doe","active":true},"updateAuthor":{"name":"john.doe","displayName":"John Doe","active":true},"comment":"Implemented API client","created":"2026-08-21T11:00:00.000+0700","updated":"2026-08-21T11:00:00.000+0700","started":"2026-08-21T09:00:00.000+0700","timeSpent":"2h","timeSpentSeconds":7200,"id":"10030","issueId":"12345"}</code> |
| Get Worklog | Đọc một worklog | `GET /rest/api/2/issue/{issueIdOrKey}/worklog/{id}` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key.<br>**Path** <code>id</code> — <code>string</code> — **R** — Worklog ID. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/issue/PROJ-123/worklog/10030</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;$ref&quot;: &quot;#schema-worklogbean&quot;&#10;  }&#10;}</code></pre> | <code>{"id":"10030","issueId":"12345","comment":"Implementation","started":"2026-08-21T09:00:00.000+0700","timeSpent":"2h","timeSpentSeconds":7200,"author":{"name":"john.doe","displayName":"John Doe","active":true}}</code> |
| Update Worklog | Sửa worklog | `PUT /rest/api/2/issue/{issueIdOrKey}/worklog/{id}` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key.<br>**Path** <code>id</code> — <code>string</code> — **R** — Worklog ID.<br>**Query** <code>adjustEstimate</code> — <code>string</code> — **O** — Adjustment mode.<br>**Query** <code>newEstimate</code> — <code>string</code> — **O** — New remaining estimate khi phù hợp. | <pre><code class="language-json">{&#10;  &quot;type&quot;: &quot;object&quot;,&#10;  &quot;properties&quot;: {&#10;    &quot;comment&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Comment mới.&quot;&#10;    },&#10;    &quot;visibility&quot;: {&#10;      &quot;$ref&quot;: &quot;#schema-visibilitybean&quot;,&#10;      &quot;description&quot;: &quot;Visibility mới.&quot;&#10;    },&#10;    &quot;started&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;format&quot;: &quot;date-time&quot;,&#10;      &quot;description&quot;: &quot;Start time mới.&quot;&#10;    },&#10;    &quot;timeSpent&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Duration mới.&quot;,&#10;      &quot;x-requiredCondition&quot;: &quot;See description&quot;&#10;    },&#10;    &quot;timeSpentSeconds&quot;: {&#10;      &quot;type&quot;: &quot;integer&quot;,&#10;      &quot;description&quot;: &quot;Duration seconds mới. Gửi `timeSpent` hoặc `timeSpentSeconds`.&quot;,&#10;      &quot;x-requiredCondition&quot;: &quot;See description&quot;&#10;    },&#10;    &quot;server-managed fields&quot;: {&#10;      &quot;description&quot;: &quot;Không update trực tiếp.&quot;,&#10;      &quot;readOnly&quot;: true&#10;    }&#10;  }&#10;}</code></pre> | <code>{"comment":"Implementation + review","timeSpentSeconds":9000}</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;$ref&quot;: &quot;#schema-worklogbean&quot;&#10;  }&#10;}</code></pre> | <code>{"id":"10030","issueId":"12345","comment":"Implementation + review","timeSpent":"2h 30m","timeSpentSeconds":9000,"updated":"2026-08-21T12:30:00.000+0700"}</code> |
| Delete Worklog | Xóa worklog | `DELETE /rest/api/2/issue/{issueIdOrKey}/worklog/{id}` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key.<br>**Path** <code>id</code> — <code>string</code> — **R** — Worklog ID.<br>**Query** <code>adjustEstimate</code> — <code>string</code> — **O** — Adjustment mode.<br>**Query** <code>newEstimate</code> — <code>string</code> — **O** — New estimate.<br>**Query** <code>increaseBy</code> — <code>string</code> — **O** — Increase remaining estimate. | <pre><code class="language-json">null</code></pre> | <code>DELETE /rest/api/2/issue/PROJ-123/worklog/10030?adjustEstimate=auto</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 204,&#10;  &quot;body&quot;: null&#10;}</code></pre> | <code>204 No Content</code> |

## 8. Watcher / Vote

| Tên | Chức năng | Endpoint | Params chi tiết | Request Structure | Request Example | Response Structure | Response Example |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Get Watchers | Lấy watcher state/list | `GET /rest/api/2/issue/{issueIdOrKey}/watchers` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/issue/PROJ-123/watchers</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {&#10;      &quot;self&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;,&#10;        &quot;format&quot;: &quot;uri&quot;,&#10;        &quot;description&quot;: &quot;Watcher resource URL.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;isWatching&quot;: {&#10;        &quot;type&quot;: &quot;boolean&quot;,&#10;        &quot;description&quot;: &quot;Current user có watch issue.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;watchCount&quot;: {&#10;        &quot;type&quot;: &quot;integer&quot;,&#10;        &quot;description&quot;: &quot;Số watchers.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;watchers&quot;: {&#10;        &quot;type&quot;: &quot;array&quot;,&#10;        &quot;items&quot;: {&#10;          &quot;$ref&quot;: &quot;#schema-userbean&quot;&#10;        },&#10;        &quot;description&quot;: &quot;Danh sách watchers; có thể bị ẩn nếu thiếu View voters/watchers permission.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      }&#10;    }&#10;  }&#10;}</code></pre> | <code>{"self":"https://jira.example.com/rest/api/2/issue/PROJ-123/watchers","isWatching":false,"watchCount":2,"watchers":[{"name":"john.doe","displayName":"John Doe","active":true},{"name":"jane.doe","displayName":"Jane Doe","active":true}]}</code> |
| Add Watcher | Thêm user vào watcher list | `POST /rest/api/2/issue/{issueIdOrKey}/watchers` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key.<br>**Query** <code>userName</code> — <code>string</code> — **O** — Username; API schema cũng chấp nhận username trong body string tùy client/representation. | <pre><code class="language-json">{&#10;  &quot;type&quot;: &quot;object&quot;,&#10;  &quot;properties&quot;: {&#10;    &quot;body&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Username dưới dạng JSON string, ví dụ `\&quot;john.doe\&quot;`; nếu dùng query `userName`, body có thể bỏ theo operation signature/client.&quot;&#10;    }&#10;  }&#10;}</code></pre> | <code>"john.doe"</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 204,&#10;  &quot;body&quot;: null&#10;}</code></pre> | <code>204 No Content</code> |
| Remove Watcher | Xóa watcher | `DELETE /rest/api/2/issue/{issueIdOrKey}/watchers` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key.<br>**Query** <code>userName / username</code> — <code>string</code> — **R** — Username cần remove; exact parameter name phụ thuộc representation client nhưng official 10.x expose `userName` và compatibility `username`. | <pre><code class="language-json">null</code></pre> | <code>DELETE /rest/api/2/issue/PROJ-123/watchers?userName=john.doe</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 204,&#10;  &quot;body&quot;: null&#10;}</code></pre> | <code>204 No Content</code> |
| Get Votes | Lấy trạng thái/số vote và voters | `GET /rest/api/2/issue/{issueIdOrKey}/votes` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/issue/PROJ-123/votes</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {&#10;      &quot;self&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;,&#10;        &quot;format&quot;: &quot;uri&quot;,&#10;        &quot;description&quot;: &quot;Vote resource URL.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;votes&quot;: {&#10;        &quot;type&quot;: &quot;integer&quot;,&#10;        &quot;description&quot;: &quot;Số votes.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;hasVoted&quot;: {&#10;        &quot;type&quot;: &quot;boolean&quot;,&#10;        &quot;description&quot;: &quot;Current user đã vote.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;voters&quot;: {&#10;        &quot;type&quot;: &quot;array&quot;,&#10;        &quot;items&quot;: {&#10;          &quot;$ref&quot;: &quot;#schema-userbean&quot;&#10;        },&#10;        &quot;description&quot;: &quot;Danh sách voters; có thể bị ẩn theo permission.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      }&#10;    }&#10;  }&#10;}</code></pre> | <code>{"self":"https://jira.example.com/rest/api/2/issue/PROJ-123/votes","votes":3,"hasVoted":true,"voters":[{"name":"john.doe","displayName":"John Doe","active":true}]}</code> |
| Vote Issue | Current user vote issue | `POST /rest/api/2/issue/{issueIdOrKey}/votes` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key. | <pre><code class="language-json">null</code></pre> | <code>POST /rest/api/2/issue/PROJ-123/votes</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 204,&#10;  &quot;body&quot;: null&#10;}</code></pre> | <code>204 No Content</code> |
| Remove Vote | Current user bỏ vote | `DELETE /rest/api/2/issue/{issueIdOrKey}/votes` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key. | <pre><code class="language-json">null</code></pre> | <code>DELETE /rest/api/2/issue/PROJ-123/votes</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 204,&#10;  &quot;body&quot;: null&#10;}</code></pre> | <code>204 No Content</code> |

## 9. Project

| Tên | Chức năng | Endpoint | Params chi tiết | Request Structure | Request Example | Response Structure | Response Example |
| --- | --- | --- | --- | --- | --- | --- | --- |
| List Projects | Lấy projects user có thể xem | `GET /rest/api/2/project` | **Query** <code>includeArchived</code> — <code>boolean</code> — **O** — Có include archived projects.<br>**Query** <code>expand</code> — <code>string</code> — **O** — Expansion.<br>**Query** <code>recent</code> — <code>integer</code> — **O** — Giới hạn theo recent projects nếu dùng.<br>**Query** <code>browseArchive</code> — <code>boolean</code> — **O** — Browse archived projects tùy permission. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/project?includeArchived=false</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {}&#10;  }&#10;}</code></pre> | <code>[{"id":"10000","key":"PROJ","name":"Backend Project","projectTypeKey":"software","self":"https://jira.example.com/rest/api/2/project/10000"}]</code> |
| Get Project | Đọc chi tiết project | `GET /rest/api/2/project/{projectIdOrKey}` | **Path** <code>projectIdOrKey</code> — <code>string</code> — **R** — Project ID/key.<br>**Query** <code>expand</code> — <code>string</code> — **O** — Ví dụ `description,lead,url,projectKeys`. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/project/PROJ?expand=lead,projectKeys</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;$ref&quot;: &quot;#schema-projectbean&quot;&#10;  }&#10;}</code></pre> | <code>{"id":"10000","key":"PROJ","name":"Backend Project","description":"Core backend services","lead":{"name":"admin","displayName":"Admin","active":true},"projectTypeKey":"software","assigneeType":"PROJECT_LEAD","archived":false}</code> |
| Create Project | Tạo project — yêu cầu admin permission | `POST /rest/api/2/project` | — Không có path/query parameter. | <pre><code class="language-json">{&#10;  &quot;type&quot;: &quot;object&quot;,&#10;  &quot;properties&quot;: {&#10;    &quot;key&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Project key.&quot;&#10;    },&#10;    &quot;name&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Project name.&quot;&#10;    },&#10;    &quot;projectTypeKey&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Project type, ví dụ `software`, `business` tùy installed apps.&quot;&#10;    },&#10;    &quot;projectTemplateKey&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Template key nếu tạo từ template.&quot;&#10;    },&#10;    &quot;description&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Description.&quot;&#10;    },&#10;    &quot;lead&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Lead username.&quot;&#10;    },&#10;    &quot;url&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Project URL.&quot;&#10;    },&#10;    &quot;assigneeType&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;`PROJECT_LEAD` hoặc `UNASSIGNED` theo configuration.&quot;&#10;    },&#10;    &quot;avatarId&quot;: {&#10;      &quot;type&quot;: &quot;integer&quot;,&#10;      &quot;description&quot;: &quot;Avatar ID.&quot;&#10;    },&#10;    &quot;issueSecurityScheme&quot;: {&#10;      &quot;type&quot;: &quot;integer&quot;,&#10;      &quot;description&quot;: &quot;Issue security scheme ID.&quot;&#10;    },&#10;    &quot;permissionScheme&quot;: {&#10;      &quot;type&quot;: &quot;integer&quot;,&#10;      &quot;description&quot;: &quot;Permission scheme ID.&quot;&#10;    },&#10;    &quot;notificationScheme&quot;: {&#10;      &quot;type&quot;: &quot;integer&quot;,&#10;      &quot;description&quot;: &quot;Notification scheme ID.&quot;&#10;    },&#10;    &quot;workflowSchemeId&quot;: {&#10;      &quot;type&quot;: &quot;integer&quot;,&#10;      &quot;description&quot;: &quot;Workflow scheme ID khi create nếu supported/configured.&quot;&#10;    },&#10;    &quot;categoryId&quot;: {&#10;      &quot;type&quot;: &quot;integer&quot;,&#10;      &quot;description&quot;: &quot;Project category ID.&quot;&#10;    }&#10;  },&#10;  &quot;required&quot;: [&#10;    &quot;key&quot;,&#10;    &quot;name&quot;,&#10;    &quot;projectTypeKey&quot;,&#10;    &quot;lead&quot;&#10;  ]&#10;}</code></pre> | <code>{"key":"NEW","name":"New Backend Project","projectTypeKey":"software","projectTemplateKey":"com.pyxis.greenhopper.jira:gh-scrum-template","lead":"admin","assigneeType":"PROJECT_LEAD","description":"Project created by integration"}</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 201,&#10;  &quot;body&quot;: {&#10;    &quot;$ref&quot;: &quot;#schema-projectidentity&quot;&#10;  }&#10;}</code></pre> | <code>{"id":"10100","key":"NEW","self":"https://jira.example.com/rest/api/2/project/10100"}</code> |
| Update Project | Cập nhật project | `PUT /rest/api/2/project/{projectIdOrKey}` | **Path** <code>projectIdOrKey</code> — <code>string</code> — **R** — Project ID/key.<br>**Query** <code>expand</code> — <code>string</code> — **O** — Expansion response. | <pre><code class="language-json">{&#10;  &quot;type&quot;: &quot;object&quot;,&#10;  &quot;properties&quot;: {&#10;    &quot;key&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Project key.&quot;&#10;    },&#10;    &quot;name&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Project name.&quot;&#10;    },&#10;    &quot;projectTypeKey&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Project type, ví dụ `software`, `business` tùy installed apps.&quot;&#10;    },&#10;    &quot;projectTemplateKey&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Template key nếu tạo từ template.&quot;&#10;    },&#10;    &quot;description&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Description.&quot;&#10;    },&#10;    &quot;lead&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Lead username.&quot;&#10;    },&#10;    &quot;url&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Project URL.&quot;&#10;    },&#10;    &quot;assigneeType&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;`PROJECT_LEAD` hoặc `UNASSIGNED` theo configuration.&quot;&#10;    },&#10;    &quot;avatarId&quot;: {&#10;      &quot;type&quot;: &quot;integer&quot;,&#10;      &quot;description&quot;: &quot;Avatar ID.&quot;&#10;    },&#10;    &quot;issueSecurityScheme&quot;: {&#10;      &quot;type&quot;: &quot;integer&quot;,&#10;      &quot;description&quot;: &quot;Issue security scheme ID.&quot;&#10;    },&#10;    &quot;permissionScheme&quot;: {&#10;      &quot;type&quot;: &quot;integer&quot;,&#10;      &quot;description&quot;: &quot;Permission scheme ID.&quot;&#10;    },&#10;    &quot;notificationScheme&quot;: {&#10;      &quot;type&quot;: &quot;integer&quot;,&#10;      &quot;description&quot;: &quot;Notification scheme ID.&quot;&#10;    },&#10;    &quot;categoryId&quot;: {&#10;      &quot;type&quot;: &quot;integer&quot;,&#10;      &quot;description&quot;: &quot;Project category ID.&quot;&#10;    }&#10;  }&#10;}</code></pre> | <code>{"name":"Backend Platform","description":"Core backend platform","lead":"teamlead","assigneeType":"PROJECT_LEAD"}</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;$ref&quot;: &quot;#schema-projectbean&quot;&#10;  }&#10;}</code></pre> | <code>{"id":"10000","key":"PROJ","name":"Backend Platform","description":"Core backend platform","lead":{"name":"teamlead","displayName":"Team Lead","active":true},"projectTypeKey":"software"}</code> |
| Delete Project | Xóa project | `DELETE /rest/api/2/project/{projectIdOrKey}` | **Path** <code>projectIdOrKey</code> — <code>string</code> — **R** — Project ID/key. | <pre><code class="language-json">null</code></pre> | <code>DELETE /rest/api/2/project/PROJ</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 204,&#10;  &quot;body&quot;: null&#10;}</code></pre> | <code>204 No Content</code> |
| Get Project Components | Lấy components | `GET /rest/api/2/project/{projectIdOrKey}/components` | **Path** <code>projectIdOrKey</code> — <code>string</code> — **R** — Project ID/key. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/project/PROJ/components</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {}&#10;  }&#10;}</code></pre> | <code>[{"self":"https://jira.example.com/rest/api/2/component/10010","id":"10010","name":"Backend","description":"Backend services","lead":{"name":"john.doe","displayName":"John Doe","active":true},"assigneeType":"PROJECT_LEAD","projectId":10000}]</code> |
| Get Project Versions — paginated | Lấy versions có pagination | `GET /rest/api/2/project/{projectIdOrKey}/version` | **Path** <code>projectIdOrKey</code> — <code>string</code> — **R** — Project ID/key.<br>**Query** <code>startAt</code> — <code>integer</code> — **O** — Offset.<br>**Query** <code>maxResults</code> — <code>integer</code> — **O** — Page size.<br>**Query** <code>orderBy</code> — <code>string</code> — **O** — Ví dụ `sequence`, `name`, `startDate`, `releaseDate`.<br>**Query** <code>expand</code> — <code>string</code> — **O** — Expansion. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/project/PROJ/version?startAt=0&maxResults=50&orderBy=releaseDate</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {&#10;      &quot;startAt&quot;: {&#10;        &quot;type&quot;: &quot;integer&quot;,&#10;        &quot;description&quot;: &quot;Offset.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;maxResults&quot;: {&#10;        &quot;type&quot;: &quot;integer&quot;,&#10;        &quot;description&quot;: &quot;Page size.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;total&quot;: {&#10;        &quot;type&quot;: &quot;integer&quot;,&#10;        &quot;description&quot;: &quot;Total.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;isLast&quot;: {&#10;        &quot;type&quot;: &quot;boolean&quot;,&#10;        &quot;description&quot;: &quot;Last page.&quot;&#10;      },&#10;      &quot;values&quot;: {&#10;        &quot;type&quot;: &quot;array&quot;,&#10;        &quot;items&quot;: {&#10;          &quot;$ref&quot;: &quot;#schema-versionbean&quot;&#10;        },&#10;        &quot;description&quot;: &quot;VersionBean; xem §15.10.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      }&#10;    }&#10;  }&#10;}</code></pre> | <code>{"startAt":0,"maxResults":50,"total":1,"isLast":true,"values":[{"id":"10050","name":"1.2.0","released":false,"archived":false,"startDate":"2026-08-01","releaseDate":"2026-08-31","projectId":10000}]}</code> |
| Get Project Versions | Lấy versions không paged representation | `GET /rest/api/2/project/{projectIdOrKey}/versions` | **Path** <code>projectIdOrKey</code> — <code>string</code> — **R** — Project ID/key.<br>**Query** <code>expand</code> — <code>string</code> — **O** — Expansion. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/project/PROJ/versions</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {}&#10;  }&#10;}</code></pre> | <code>[{"id":"10050","name":"1.2.0","released":false,"archived":false,"releaseDate":"2026-08-31","projectId":10000}]</code> |
| Get Project Statuses | Mapping issue type → statuses trong project | `GET /rest/api/2/project/{projectIdOrKey}/statuses` | **Path** <code>projectIdOrKey</code> — <code>string</code> — **R** — Project ID/key. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/project/PROJ/statuses</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {}&#10;  }&#10;}</code></pre> | <code>[{"id":"10001","name":"Task","subtask":false,"statuses":[{"id":"1","name":"Open","statusCategory":{"id":2,"key":"new","name":"To Do"}},{"id":"3","name":"In Progress","statusCategory":{"id":4,"key":"indeterminate","name":"In Progress"}}]}]</code> |
| Get Project Roles | Lấy map role name → role URL | `GET /rest/api/2/project/{projectIdOrKey}/role` | **Path** <code>projectIdOrKey</code> — <code>string</code> — **R** — Project ID/key. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/project/PROJ/role</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {&#10;      &quot;&lt;role name&gt;&quot;: {&#10;        &quot;type&quot;: &quot;object&quot;,&#10;        &quot;additionalProperties&quot;: {&#10;          &quot;type&quot;: &quot;string&quot;&#10;        },&#10;        &quot;description&quot;: &quot;Mỗi key là role name; value là REST URL của role instance trong project.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      }&#10;    }&#10;  }&#10;}</code></pre> | <code>{"Administrators":"https://jira.example.com/rest/api/2/project/PROJ/role/10002","Developers":"https://jira.example.com/rest/api/2/project/PROJ/role/10001"}</code> |
| Get Project Role | Lấy actors của project role | `GET /rest/api/2/project/{projectIdOrKey}/role/{id}` | **Path** <code>projectIdOrKey</code> — <code>string</code> — **R** — Project ID/key.<br>**Path** <code>id</code> — <code>integer/string</code> — **R** — Role ID. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/project/PROJ/role/10001</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {&#10;      &quot;self&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;,&#10;        &quot;format&quot;: &quot;uri&quot;,&#10;        &quot;description&quot;: &quot;Role URL.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;name&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;,&#10;        &quot;description&quot;: &quot;Role name.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;id&quot;: {&#10;        &quot;type&quot;: [&#10;          &quot;integer&quot;,&#10;          &quot;string&quot;&#10;        ],&#10;        &quot;description&quot;: &quot;Role ID.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;description&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;,&#10;        &quot;description&quot;: &quot;Description.&quot;&#10;      },&#10;      &quot;actors&quot;: {&#10;        &quot;type&quot;: &quot;array&quot;,&#10;        &quot;items&quot;: {&#10;          &quot;$ref&quot;: &quot;#schema-roleactorbean&quot;&#10;        },&#10;        &quot;description&quot;: &quot;Actors. Actor thường gồm `id`, `displayName`, `type`, `name`, và `avatarUrl` nếu có.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      }&#10;    }&#10;  }&#10;}</code></pre> | <code>{"self":"https://jira.example.com/rest/api/2/project/PROJ/role/10001","name":"Developers","id":10001,"description":"Project developers","actors":[{"id":20001,"displayName":"John Doe","type":"atlassian-user-role-actor","name":"john.doe"}]}</code> |
| Add Role Actors | Thêm user/group vào project role | `POST /rest/api/2/project/{projectIdOrKey}/role/{id}` | **Path** <code>projectIdOrKey</code> — <code>string</code> — **R** — Project ID/key.<br>**Path** <code>id</code> — <code>integer/string</code> — **R** — Role ID. | <pre><code class="language-json">{&#10;  &quot;type&quot;: &quot;object&quot;,&#10;  &quot;properties&quot;: {&#10;    &quot;user&quot;: {&#10;      &quot;type&quot;: &quot;array&quot;,&#10;      &quot;items&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;&#10;      },&#10;      &quot;description&quot;: &quot;Usernames cần add.&quot;&#10;    },&#10;    &quot;group&quot;: {&#10;      &quot;type&quot;: &quot;array&quot;,&#10;      &quot;items&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;&#10;      },&#10;      &quot;description&quot;: &quot;Group names cần add. Ít nhất một trong `user`/`group`.&quot;&#10;    }&#10;  }&#10;}</code></pre> | <code>{"user":["john.doe"],"group":["jira-developers"]}</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {&#10;      &quot;self&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;,&#10;        &quot;format&quot;: &quot;uri&quot;,&#10;        &quot;description&quot;: &quot;Role URL.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;name&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;,&#10;        &quot;description&quot;: &quot;Role name.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;id&quot;: {&#10;        &quot;type&quot;: [&#10;          &quot;integer&quot;,&#10;          &quot;string&quot;&#10;        ],&#10;        &quot;description&quot;: &quot;Role ID.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;description&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;,&#10;        &quot;description&quot;: &quot;Description.&quot;&#10;      },&#10;      &quot;actors&quot;: {&#10;        &quot;type&quot;: &quot;array&quot;,&#10;        &quot;items&quot;: {&#10;          &quot;$ref&quot;: &quot;#schema-roleactorbean&quot;&#10;        },&#10;        &quot;description&quot;: &quot;Actors. Actor thường gồm `id`, `displayName`, `type`, `name`, và `avatarUrl` nếu có.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      }&#10;    }&#10;  }&#10;}</code></pre> | <code>{"self":"https://jira.example.com/rest/api/2/project/PROJ/role/10001","name":"Developers","id":10001,"actors":[{"id":20001,"displayName":"John Doe","type":"atlassian-user-role-actor","name":"john.doe"},{"id":30001,"displayName":"jira-developers","type":"atlassian-group-role-actor","name":"jira-developers"}]}</code> |
| Remove Role Actor | Xóa user/group khỏi role | `DELETE /rest/api/2/project/{projectIdOrKey}/role/{id}` | **Path** <code>projectIdOrKey</code> — <code>string</code> — **R** — Project ID/key.<br>**Path** <code>id</code> — <code>integer/string</code> — **R** — Role ID.<br>**Query** <code>user</code> — <code>string</code> — **Conditional** — Username cần remove.<br>**Query** <code>group</code> — <code>string</code> — **Conditional** — Group cần remove. Dùng user hoặc group. | <pre><code class="language-json">null</code></pre> | <code>DELETE /rest/api/2/project/PROJ/role/10001?user=john.doe</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 204,&#10;  &quot;body&quot;: null&#10;}</code></pre> | <code>204 No Content</code> |

## 10. User / Current User

| Tên | Chức năng | Endpoint | Params chi tiết | Request Structure | Request Example | Response Structure | Response Example |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Get Current User | Lấy user tương ứng token/session hiện tại | `GET /rest/api/2/myself` | — Không có path/query parameter. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/myself</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;$ref&quot;: &quot;#schema-userbean&quot;&#10;  }&#10;}</code></pre> | <code>{"self":"https://jira.example.com/rest/api/2/user?username=integration-user","name":"integration-user","key":"JIRAUSER10001","emailAddress":"jira-api@example.com","displayName":"Integration User","active":true,"timeZone":"Asia/Bangkok"}</code> |
| Get User | Đọc user theo username/key | `GET /rest/api/2/user` | **Query** <code>username</code> — <code>string</code> — **Conditional** — Username.<br>**Query** <code>key</code> — <code>string</code> — **Conditional** — User key. Dùng username hoặc key.<br>**Query** <code>includeDeleted</code> — <code>boolean</code> — **O** — Include deleted users nếu endpoint/permission cho phép. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/user?username=john.doe</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;$ref&quot;: &quot;#schema-userbean&quot;&#10;  }&#10;}</code></pre> | <code>{"self":"https://jira.example.com/rest/api/2/user?username=john.doe","name":"john.doe","key":"JIRAUSER10002","emailAddress":"john@example.com","displayName":"John Doe","active":true,"timeZone":"Asia/Bangkok"}</code> |
| Search Users | Search users | `GET /rest/api/2/user/search` | **Query** <code>username</code> — <code>string</code> — **O** — Search term/username prefix theo operation semantics.<br>**Query** <code>startAt</code> — <code>integer</code> — **O** — Offset.<br>**Query** <code>maxResults</code> — <code>integer</code> — **O** — Page size; Jira 10.x áp server-side limit cho user search.<br>**Query** <code>includeActive</code> — <code>boolean</code> — **O** — Include active.<br>**Query** <code>includeInactive</code> — <code>boolean</code> — **O** — Include inactive. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/user/search?username=john&startAt=0&maxResults=50&includeActive=true</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {}&#10;  }&#10;}</code></pre> | <code>[{"name":"john.doe","key":"JIRAUSER10002","displayName":"John Doe","emailAddress":"john@example.com","active":true},{"name":"john.smith","key":"JIRAUSER10003","displayName":"John Smith","active":true}]</code> |
| User Picker | Autocomplete users | `GET /rest/api/2/user/picker` | **Query** <code>query</code> — <code>string</code> — **R** — Text tìm kiếm.<br>**Query** <code>maxResults</code> — <code>integer</code> — **O** — Max results.<br>**Query** <code>exclude</code> — <code>array/string</code> — **O** — Users cần exclude.<br>**Query** <code>showAvatar</code> — <code>boolean</code> — **O** — Có include avatar trong picker representation. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/user/picker?query=john&maxResults=10&showAvatar=true</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {&#10;      &quot;users&quot;: {&#10;        &quot;type&quot;: &quot;array&quot;,&#10;        &quot;items&quot;: {&#10;          &quot;type&quot;: &quot;object&quot;,&#10;          &quot;description&quot;: &quot;Atlassian type: UserPickerUser&quot;&#10;        },&#10;        &quot;description&quot;: &quot;Picker results; thường chứa `name`, `key`, `displayName`, `html`, `avatarUrl` nếu requested.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;total&quot;: {&#10;        &quot;type&quot;: &quot;integer&quot;,&#10;        &quot;description&quot;: &quot;Tổng matched/returned tùy representation.&quot;&#10;      },&#10;      &quot;header&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;,&#10;        &quot;description&quot;: &quot;Picker header text.&quot;&#10;      },&#10;      &quot;footer&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;,&#10;        &quot;description&quot;: &quot;Picker footer text.&quot;&#10;      }&#10;    }&#10;  }&#10;}</code></pre> | <code>{"users":[{"name":"john.doe","key":"JIRAUSER10002","displayName":"John Doe","html":"John Doe (john.doe)","avatarUrl":"https://jira.example.com/secure/useravatar?size=xsmall&ownerId=john.doe"}],"total":1}</code> |
| Find Assignable Users | Tìm users có thể assign cho issue/project | `GET /rest/api/2/user/assignable/search` | **Query** <code>username</code> — <code>string</code> — **O** — Filter username.<br>**Query** <code>issueKey</code> — <code>string</code> — **Conditional** — Issue context.<br>**Query** <code>project</code> — <code>string</code> — **Conditional** — Project key/id context nếu không dùng issueKey.<br>**Query** <code>actionDescriptorId</code> — <code>integer</code> — **O** — Workflow action context.<br>**Query** <code>maxResults</code> — <code>integer</code> — **O** — Max results. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/user/assignable/search?username=john&issueKey=PROJ-123&maxResults=50</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {}&#10;  }&#10;}</code></pre> | <code>[{"name":"john.doe","key":"JIRAUSER10002","displayName":"John Doe","active":true}]</code> |
| Create User | Tạo Jira user — admin | `POST /rest/api/2/user` | — Không có path/query parameter. | <pre><code class="language-json">{&#10;  &quot;type&quot;: &quot;object&quot;,&#10;  &quot;properties&quot;: {&#10;    &quot;active&quot;: {&#10;      &quot;type&quot;: &quot;boolean&quot;,&#10;      &quot;description&quot;: &quot;Active state.&quot;&#10;    },&#10;    &quot;applicationKeys&quot;: {&#10;      &quot;type&quot;: &quot;array&quot;,&#10;      &quot;items&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;&#10;      },&#10;      &quot;description&quot;: &quot;Application access keys, ví dụ `jira-software`.&quot;&#10;    },&#10;    &quot;displayName&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Display name.&quot;&#10;    },&#10;    &quot;emailAddress&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Email.&quot;&#10;    },&#10;    &quot;key&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Server-managed user key; schema có field này nhưng không nên set khi create.&quot;,&#10;      &quot;readOnly&quot;: true&#10;    },&#10;    &quot;name&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Username.&quot;&#10;    },&#10;    &quot;notification&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Notification behavior flag/string theo API representation.&quot;&#10;    },&#10;    &quot;password&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Password; nếu bỏ, Jira có thể generate theo server behavior/config.&quot;&#10;    },&#10;    &quot;self&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;format&quot;: &quot;uri&quot;,&#10;      &quot;description&quot;: &quot;Server-managed REST URL.&quot;,&#10;      &quot;readOnly&quot;: true&#10;    }&#10;  },&#10;  &quot;required&quot;: [&#10;    &quot;displayName&quot;,&#10;    &quot;emailAddress&quot;,&#10;    &quot;name&quot;&#10;  ]&#10;}</code></pre> | <code>{"name":"api.user","password":"Generated-Secret-ChangeMe","emailAddress":"api.user@example.com","displayName":"API User","applicationKeys":["jira-software"],"active":true}</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 201,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {&#10;      &quot;active&quot;: {&#10;        &quot;type&quot;: &quot;boolean&quot;,&#10;        &quot;description&quot;: &quot;Active state.&quot;&#10;      },&#10;      &quot;applicationKeys&quot;: {&#10;        &quot;type&quot;: &quot;array&quot;,&#10;        &quot;items&quot;: {&#10;          &quot;type&quot;: &quot;string&quot;&#10;        },&#10;        &quot;description&quot;: &quot;Application access keys, ví dụ `jira-software`.&quot;&#10;      },&#10;      &quot;displayName&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;,&#10;        &quot;description&quot;: &quot;Display name.&quot;&#10;      },&#10;      &quot;emailAddress&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;,&#10;        &quot;description&quot;: &quot;Email.&quot;&#10;      },&#10;      &quot;key&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;,&#10;        &quot;description&quot;: &quot;Server-managed user key; schema có field này nhưng không nên set khi create.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;name&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;,&#10;        &quot;description&quot;: &quot;Username.&quot;&#10;      },&#10;      &quot;notification&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;,&#10;        &quot;description&quot;: &quot;Notification behavior flag/string theo API representation.&quot;&#10;      },&#10;      &quot;password&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;,&#10;        &quot;description&quot;: &quot;Password; nếu bỏ, Jira có thể generate theo server behavior/config.&quot;&#10;      },&#10;      &quot;self&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;,&#10;        &quot;format&quot;: &quot;uri&quot;,&#10;        &quot;description&quot;: &quot;Server-managed REST URL.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      }&#10;    },&#10;    &quot;required&quot;: [&#10;      &quot;displayName&quot;,&#10;      &quot;emailAddress&quot;,&#10;      &quot;name&quot;&#10;    ]&#10;  }&#10;}</code></pre> | <code>{"self":"https://jira.example.com/rest/api/2/user?username=api.user","key":"JIRAUSER10100","name":"api.user","displayName":"API User","emailAddress":"api.user@example.com","active":true,"applicationKeys":["jira-software"]}</code> |
| Delete User | Xóa Jira user — admin | `DELETE /rest/api/2/user` | **Query** <code>username</code> — <code>string</code> — **Conditional** — Username.<br>**Query** <code>key</code> — <code>string</code> — **Conditional** — User key. Dùng username hoặc key. | <pre><code class="language-json">null</code></pre> | <code>DELETE /rest/api/2/user?username=api.user</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 204,&#10;  &quot;body&quot;: null&#10;}</code></pre> | <code>204 No Content</code> |

## 11. Field / Issue Metadata

| Tên | Chức năng | Endpoint | Params chi tiết | Request Structure | Request Example | Response Structure | Response Example |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Get All Fields | Lấy system + custom fields | `GET /rest/api/2/field` | — Không có path/query parameter. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/field</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {}&#10;  }&#10;}</code></pre> | <code>[{"id":"summary","name":"Summary","custom":false,"orderable":true,"navigable":true,"searchable":true,"clauseNames":["summary"],"schema":{"type":"string","system":"summary"}},{"id":"customfield_10500","name":"Customer ID","custom":true,"orderable":true,"navigable":true,"searchable":true,"clauseNames":["cf[10500]","Customer ID"],"schema":{"type":"string","custom":"com.atlassian.jira.plugin.system.customfieldtypes:textfield","customId":10500}}]</code> |
| Create Custom Field | Tạo custom field — admin | `POST /rest/api/2/field` | — Không có path/query parameter. | <pre><code class="language-json">{&#10;  &quot;type&quot;: &quot;object&quot;,&#10;  &quot;properties&quot;: {&#10;    &quot;name&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Custom field name.&quot;&#10;    },&#10;    &quot;description&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Description.&quot;&#10;    },&#10;    &quot;type&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Custom field type module key.&quot;&#10;    },&#10;    &quot;searcherKey&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Searcher module key; tùy field type.&quot;&#10;    },&#10;    &quot;projectIds&quot;: {&#10;      &quot;type&quot;: &quot;array&quot;,&#10;      &quot;items&quot;: {&#10;        &quot;type&quot;: &quot;integer&quot;&#10;      },&#10;      &quot;description&quot;: &quot;Project contexts nếu API hỗ trợ trực tiếp.&quot;&#10;    },&#10;    &quot;issueTypeIds&quot;: {&#10;      &quot;type&quot;: &quot;array&quot;,&#10;      &quot;items&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;&#10;      },&#10;      &quot;description&quot;: &quot;Issue type contexts nếu API hỗ trợ trực tiếp.&quot;&#10;    },&#10;    &quot;id&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;description&quot;: &quot;Server-generated field ID; schema có thể expose.&quot;,&#10;      &quot;readOnly&quot;: true&#10;    },&#10;    &quot;self&quot;: {&#10;      &quot;type&quot;: &quot;string&quot;,&#10;      &quot;format&quot;: &quot;uri&quot;,&#10;      &quot;description&quot;: &quot;Server-generated URL.&quot;,&#10;      &quot;readOnly&quot;: true&#10;    }&#10;  },&#10;  &quot;required&quot;: [&#10;    &quot;name&quot;,&#10;    &quot;type&quot;&#10;  ]&#10;}</code></pre> | <code>{"name":"Customer ID","description":"External customer identifier","type":"com.atlassian.jira.plugin.system.customfieldtypes:textfield","searcherKey":"com.atlassian.jira.plugin.system.customfieldtypes:textsearcher"}</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 201,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {&#10;      &quot;id&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;,&#10;        &quot;description&quot;: &quot;Field ID, ví dụ `summary` hoặc `customfield_10500`.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;name&quot;: {&#10;        &quot;type&quot;: &quot;string&quot;,&#10;        &quot;description&quot;: &quot;Display name.&quot;&#10;      },&#10;      &quot;custom&quot;: {&#10;        &quot;type&quot;: &quot;boolean&quot;,&#10;        &quot;description&quot;: &quot;Có phải custom field.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;orderable&quot;: {&#10;        &quot;type&quot;: &quot;boolean&quot;,&#10;        &quot;description&quot;: &quot;Field có order/update semantics.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;navigable&quot;: {&#10;        &quot;type&quot;: &quot;boolean&quot;,&#10;        &quot;description&quot;: &quot;Field có navigable.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;searchable&quot;: {&#10;        &quot;type&quot;: &quot;boolean&quot;,&#10;        &quot;description&quot;: &quot;Field có searchable.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;clauseNames&quot;: {&#10;        &quot;type&quot;: &quot;array&quot;,&#10;        &quot;items&quot;: {&#10;          &quot;type&quot;: &quot;string&quot;&#10;        },&#10;        &quot;description&quot;: &quot;JQL clause names.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      },&#10;      &quot;schema&quot;: {&#10;        &quot;$ref&quot;: &quot;#schema-jsontypebean&quot;,&#10;        &quot;description&quot;: &quot;Field JSON schema: `type`, `items`, `system`, `custom`, `customId` tùy field.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      }&#10;    }&#10;  }&#10;}</code></pre> | <code>{"id":"customfield_10500","name":"Customer ID","custom":true,"orderable":true,"navigable":true,"searchable":true,"clauseNames":["cf[10500]","Customer ID"],"schema":{"type":"string","custom":"com.atlassian.jira.plugin.system.customfieldtypes:textfield","customId":10500}}</code> |
| Get Issue Types | Lấy issue types user được phép thấy | `GET /rest/api/2/issuetype` | — Không có path/query parameter. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/issuetype</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {}&#10;  }&#10;}</code></pre> | <code>[{"self":"https://jira.example.com/rest/api/2/issuetype/10001","id":"10001","description":"A task","iconUrl":"https://jira.example.com/images/icons/issuetypes/task.svg","name":"Task","subtask":false,"avatarId":10318}]</code> |
| Get Priorities | Lấy priorities | `GET /rest/api/2/priority` | — Không có path/query parameter. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/priority</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {}&#10;  }&#10;}</code></pre> | <code>[{"self":"https://jira.example.com/rest/api/2/priority/2","statusColor":"#f15C75","description":"Major problem","iconUrl":"https://jira.example.com/images/icons/priorities/high.svg","name":"High","id":"2"}]</code> |
| Get Statuses | Lấy statuses | `GET /rest/api/2/status` | — Không có path/query parameter. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/status</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {}&#10;  }&#10;}</code></pre> | <code>[{"self":"https://jira.example.com/rest/api/2/status/3","description":"Work is in progress","name":"In Progress","id":"3","statusCategory":{"self":"https://jira.example.com/rest/api/2/statuscategory/4","id":4,"key":"indeterminate","colorName":"yellow","name":"In Progress"}}]</code> |
| Get Resolutions | Lấy resolutions | `GET /rest/api/2/resolution` | — Không có path/query parameter. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/resolution</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {}&#10;  }&#10;}</code></pre> | <code>[{"self":"https://jira.example.com/rest/api/2/resolution/1","id":"1","description":"A fix for this issue is checked into the tree and tested.","name":"Fixed"}]</code> |

## 12. Workflow Metadata

| Tên | Chức năng | Endpoint | Params chi tiết | Request Structure | Request Example | Response Structure | Response Example |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Get Workflows | Lấy tất cả workflows — Jira admin permission | `GET /rest/api/2/workflow` | **Query** <code>workflowName</code> — <code>string</code> — **O** — Filter workflow theo tên. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/workflow?workflowName=Software%20Simplified%20Workflow</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {}&#10;  }&#10;}</code></pre> | <code>[{"name":"Software Simplified Workflow","description":"Generated workflow for project PROJ","lastModifiedDate":"21/Aug/26 10:30 PM","lastModifiedUser":"admin","steps":4,"isDefault":false}]</code> |
| Issue Transitions | Runtime workflow path của issue | `GET /rest/api/2/issue/{issueIdOrKey}/transitions` | **Path** <code>issueIdOrKey</code> — <code>string</code> — **R** — Issue ID/key.<br>**Query** <code>expand</code> — <code>string</code> — **O** — `transitions.fields` để lấy transition fields. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/issue/PROJ-123/transitions?expand=transitions.fields</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {&#10;      &quot;transitions&quot;: {&#10;        &quot;type&quot;: &quot;array&quot;,&#10;        &quot;items&quot;: {&#10;          &quot;$ref&quot;: &quot;#schema-transitionbean&quot;&#10;        },&#10;        &quot;description&quot;: &quot;Xem §4.&quot;,&#10;        &quot;readOnly&quot;: true&#10;      }&#10;    }&#10;  }&#10;}</code></pre> | <code>{"transitions":[{"id":"31","name":"In Progress","to":{"id":"3","name":"In Progress"}}]}</code> |
| Project Statuses | Mapping issue type → statuses từ workflow config | `GET /rest/api/2/project/{projectIdOrKey}/statuses` | **Path** <code>projectIdOrKey</code> — <code>string</code> — **R** — Project ID/key. | <pre><code class="language-json">null</code></pre> | <code>GET /rest/api/2/project/PROJ/statuses</code> | <pre><code class="language-json">{&#10;  &quot;httpStatus&quot;: 200,&#10;  &quot;body&quot;: {&#10;    &quot;type&quot;: &quot;object&quot;,&#10;    &quot;properties&quot;: {}&#10;  }&#10;}</code></pre> | <code>[{"id":"10001","name":"Task","subtask":false,"statuses":[{"id":"1","name":"Open"},{"id":"3","name":"In Progress"}]}]</code> |

## 13. Error Response

Jira REST error payload điển hình:

```json
{
  "errorMessages": [
    "Issue does not exist or you do not have permission to see it."
  ],
  "errors": {
    "summary": "You must specify a summary of the issue."
  }
}
```

| Field | Type | Mô tả |
|---|---|---|
| `errorMessages` | `array<string>` | Lỗi cấp request/resource, không gắn trực tiếp vào một field cụ thể. |
| `errors` | `object/map<string,string>` | Field ID/name → validation message. |

HTTP status thường gặp:

| HTTP | Ý nghĩa xử lý |
|---|---|
| `200` | Thành công, có body. |
| `201` | Resource được tạo. |
| `204` | Thành công, không có body. |
| `400` | Request/JQL/validation/transition không hợp lệ. |
| `401` | Authentication thất bại. |
| `403` | Đã authenticate nhưng thiếu permission. |
| `404` | Resource không tồn tại **hoặc** bị Jira che do thiếu quyền xem. |
| `409` | Conflict. |
| `500` | Jira internal/workflow/system error. |

---

## 14. Pagination Contract

Common paged representation:

```json
{
  "startAt": 0,
  "maxResults": 50,
  "total": 125,
  "isLast": false,
  "values": []
}
```

Một số endpoint dùng `issues`, `comments`, `worklogs` thay cho `values`.

| Field | Type | Mô tả |
|---|---|---|
| `startAt` | `integer` | Offset của trang hiện tại. |
| `maxResults` | `integer` | Page size Jira thực tế áp dụng. |
| `total` | `integer` | Tổng số phần tử nếu endpoint/Jira tính và trả field này. Không nên giả định luôn tồn tại. |
| `isLast` | `boolean` | Có phải trang cuối; chỉ có ở một số PageBean. |
| `values/issues/comments/worklogs` | `array` | Dữ liệu trang hiện tại. |

Client nên tăng `startAt` theo **số item thực tế nhận được**, không mặc định theo `maxResults` request.

---

## 15. Reusable Schemas

Các schema dưới đây dùng JSON Schema-like để làm contract. `$ref` là fragment link tới schema được định nghĩa trong chính file này.

<a id="schema-issuebean"></a>
### 15.1 IssueBean

```json
{
  "type": "object",
  "properties": {
    "expand": {
      "type": "string",
      "description": "Danh sách expansion đã materialize."
    },
    "id": {
      "type": "string",
      "description": "Issue ID.",
      "readOnly": true
    },
    "self": {
      "type": "string",
      "format": "uri",
      "description": "REST URL.",
      "readOnly": true
    },
    "key": {
      "type": "string",
      "description": "Issue key hiện tại.",
      "readOnly": true
    },
    "fields": {
      "type": "object",
      "additionalProperties": {},
      "description": "Field map động. Key là field ID (`summary`, `status`, `customfield_...`). Value phụ thuộc field schema.",
      "readOnly": true
    },
    "renderedFields": {
      "type": "object",
      "additionalProperties": {},
      "description": "Rendered field values khi expand."
    },
    "names": {
      "type": "object",
      "additionalProperties": {
        "type": "string"
      },
      "description": "Field ID → display name."
    },
    "schema": {
      "type": "object",
      "additionalProperties": {
        "$ref": "#schema-jsontypebean"
      },
      "description": "Field ID → field JSON schema."
    },
    "transitions": {
      "type": "array",
      "items": {
        "$ref": "#schema-transitionbean"
      },
      "description": "Transitions."
    },
    "operations": {
      "type": "object",
      "description": "Allowed operations representation."
    },
    "editmeta": {
      "$ref": "#schema-editmetabean",
      "description": "Editable field metadata."
    },
    "changelog": {
      "$ref": "#schema-changelogbean",
      "description": "Change histories."
    },
    "properties": {
      "type": "object",
      "additionalProperties": {},
      "description": "Requested issue entity properties."
    }
  }
}
```

<a id="schema-userbean"></a>
### 15.2 UserBean

```json
{
  "type": "object",
  "properties": {
    "self": {
      "type": "string",
      "format": "uri",
      "description": "User URL.",
      "readOnly": true
    },
    "name": {
      "type": "string",
      "description": "Username trong Jira Data Center."
    },
    "key": {
      "type": "string",
      "description": "Internal user key.",
      "readOnly": true
    },
    "emailAddress": {
      "type": "string",
      "description": "Email; có thể bị ẩn theo permission/config.",
      "readOnly": true
    },
    "avatarUrls": {
      "type": "object",
      "additionalProperties": {
        "type": "string"
      },
      "description": "Avatar URLs theo size.",
      "readOnly": true
    },
    "displayName": {
      "type": "string",
      "description": "Display name."
    },
    "active": {
      "type": "boolean",
      "description": "Active state."
    },
    "deleted": {
      "type": "boolean",
      "description": "Deleted flag nếu requested/includeDeleted.",
      "readOnly": true
    },
    "timeZone": {
      "type": "string",
      "description": "Timezone.",
      "readOnly": true
    },
    "locale": {
      "type": "string",
      "description": "Locale nếu representation trả.",
      "readOnly": true
    },
    "groups": {
      "type": "object",
      "description": "Groups khi expanded/authorized.",
      "readOnly": true
    },
    "applicationRoles": {
      "type": "object",
      "description": "Application roles.",
      "readOnly": true
    },
    "expand": {
      "type": "string",
      "description": "Expansions.",
      "readOnly": true
    },
    "lastLoginTime": {
      "type": "string",
      "format": "date-time",
      "description": "Last login nếu representation/permission trả.",
      "readOnly": true
    }
  }
}
```

<a id="schema-statusbean"></a>
### 15.3 StatusBean

```json
{
  "type": "object",
  "properties": {
    "self": {
      "type": "string",
      "format": "uri",
      "description": "Status URL.",
      "readOnly": true
    },
    "description": {
      "type": "string",
      "description": "Description."
    },
    "iconUrl": {
      "type": "string",
      "format": "uri",
      "description": "Icon."
    },
    "name": {
      "type": "string",
      "description": "Status name.",
      "readOnly": true
    },
    "id": {
      "type": "string",
      "description": "Status ID.",
      "readOnly": true
    },
    "statusCategory": {
      "$ref": "#schema-statuscategorybean",
      "readOnly": true,
      "description": "Status category."
    }
  }
}
```

<a id="schema-statuscategorybean"></a>
### 15.4 StatusCategoryBean

```json
{
  "type": "object",
  "properties": {
    "self": {
      "type": "string",
      "format": "uri",
      "description": "Status-category URL.",
      "readOnly": true
    },
    "id": {
      "type": "integer",
      "description": "Category ID.",
      "readOnly": true
    },
    "key": {
      "type": "string",
      "description": "Category key, ví dụ `new`, `indeterminate`, `done`.",
      "readOnly": true
    },
    "colorName": {
      "type": "string",
      "description": "UI color name.",
      "readOnly": true
    },
    "name": {
      "type": "string",
      "description": "Display name.",
      "readOnly": true
    }
  }
}
```

<a id="schema-entitypropertybean"></a>
### 15.5 EntityPropertyBean

```json
{
  "type": "object",
  "properties": {
    "key": {
      "type": "string",
      "description": "Property key."
    },
    "value": {
      "description": "Arbitrary JSON value."
    }
  },
  "required": [
    "key",
    "value"
  ]
}
```

<a id="schema-visibilitybean"></a>
### 15.6 VisibilityBean

```json
{
  "type": "object",
  "properties": {
    "type": {
      "type": "string",
      "description": "Visibility type, thường `role` hoặc `group`."
    },
    "value": {
      "type": "string",
      "description": "Role/group name."
    }
  },
  "required": [
    "type",
    "value"
  ]
}
```

<a id="schema-historymetadata"></a>
### 15.7 HistoryMetadata

```json
{
  "type": "object",
  "properties": {
    "type": {
      "type": "string",
      "description": "Metadata type identifier."
    },
    "description": {
      "type": "string",
      "description": "Description."
    },
    "descriptionKey": {
      "type": "string",
      "description": "i18n description key."
    },
    "activityDescription": {
      "type": "string",
      "description": "Activity description."
    },
    "activityDescriptionKey": {
      "type": "string",
      "description": "i18n activity key."
    },
    "emailDescription": {
      "type": "string",
      "description": "Email description."
    },
    "emailDescriptionKey": {
      "type": "string",
      "description": "i18n email description key."
    },
    "actor": {
      "$ref": "#schema-historymetadataparticipant",
      "description": "Actor."
    },
    "cause": {
      "$ref": "#schema-historymetadataparticipant",
      "description": "Cause participant."
    },
    "generator": {
      "$ref": "#schema-historymetadataparticipant",
      "description": "Generator participant."
    },
    "extraData": {
      "type": "object",
      "additionalProperties": {
        "type": "string"
      },
      "description": "Extra key/value metadata."
    }
  }
}
```

<a id="schema-commentbean"></a>
### 15.8 CommentBean

```json
{
  "type": "object",
  "properties": {
    "id": {
      "type": "string",
      "description": "Comment ID.",
      "readOnly": true
    },
    "self": {
      "type": "string",
      "format": "uri",
      "description": "REST URL.",
      "readOnly": true
    },
    "author": {
      "$ref": "#schema-userbean",
      "description": "Người tạo comment.",
      "readOnly": true
    },
    "body": {
      "type": "string",
      "description": "Nội dung comment, Jira wiki/plain text theo renderer/config."
    },
    "renderedBody": {
      "type": "string",
      "description": "Rendered HTML khi expansion/representation trả.",
      "readOnly": true
    },
    "updateAuthor": {
      "$ref": "#schema-userbean",
      "description": "Người sửa cuối.",
      "readOnly": true
    },
    "created": {
      "type": "string",
      "format": "date-time",
      "description": "Thời điểm tạo.",
      "readOnly": true
    },
    "updated": {
      "type": "string",
      "format": "date-time",
      "description": "Thời điểm cập nhật.",
      "readOnly": true
    },
    "visibility": {
      "$ref": "#schema-visibilitybean",
      "description": "Giới hạn visibility theo role/group."
    },
    "properties": {
      "type": "array",
      "items": {
        "$ref": "#schema-entitypropertybean"
      },
      "description": "Comment properties nếu API/config expose."
    }
  }
}
```

<a id="schema-attachmentbean"></a>
### 15.9 AttachmentBean

```json
{
  "type": "object",
  "properties": {
    "self": {
      "type": "string",
      "format": "uri",
      "description": "Attachment REST URL.",
      "readOnly": true
    },
    "id": {
      "type": "string",
      "description": "Attachment ID.",
      "readOnly": true
    },
    "filename": {
      "type": "string",
      "description": "Tên file.",
      "readOnly": true
    },
    "author": {
      "$ref": "#schema-userbean",
      "description": "Uploader.",
      "readOnly": true
    },
    "created": {
      "type": "string",
      "format": "date-time",
      "description": "Upload time.",
      "readOnly": true
    },
    "size": {
      "type": "integer",
      "description": "File size bytes.",
      "readOnly": true
    },
    "mimeType": {
      "type": "string",
      "description": "MIME type.",
      "readOnly": true
    },
    "content": {
      "type": "string",
      "format": "uri",
      "description": "Download/content URL.",
      "readOnly": true
    },
    "thumbnail": {
      "type": "string",
      "format": "uri",
      "description": "Thumbnail URL nếu loại file có thumbnail."
    }
  }
}
```

<a id="schema-worklogbean"></a>
### 15.10 WorklogBean

```json
{
  "type": "object",
  "properties": {
    "self": {
      "type": "string",
      "format": "uri",
      "description": "Worklog URL.",
      "readOnly": true
    },
    "author": {
      "$ref": "#schema-userbean",
      "description": "Người log work.",
      "readOnly": true
    },
    "updateAuthor": {
      "$ref": "#schema-userbean",
      "description": "Người sửa cuối.",
      "readOnly": true
    },
    "comment": {
      "type": "string",
      "description": "Comment worklog."
    },
    "created": {
      "type": "string",
      "format": "date-time",
      "description": "Thời điểm tạo.",
      "readOnly": true
    },
    "updated": {
      "type": "string",
      "format": "date-time",
      "description": "Thời điểm sửa.",
      "readOnly": true
    },
    "started": {
      "type": "string",
      "format": "date-time",
      "description": "Thời điểm bắt đầu work."
    },
    "timeSpent": {
      "type": "string",
      "description": "Human duration, ví dụ `2h 30m`."
    },
    "timeSpentSeconds": {
      "type": "integer",
      "description": "Duration seconds; dùng thay thế `timeSpent`."
    },
    "id": {
      "type": "string",
      "description": "Worklog ID.",
      "readOnly": true
    },
    "issueId": {
      "type": "string",
      "description": "Issue ID.",
      "readOnly": true
    },
    "visibility": {
      "$ref": "#schema-visibilitybean",
      "description": "Visibility role/group."
    }
  }
}
```

<a id="schema-projectbean"></a>
### 15.11 ProjectBean

```json
{
  "type": "object",
  "properties": {
    "expand": {
      "type": "string",
      "description": "Expansion."
    },
    "self": {
      "type": "string",
      "format": "uri",
      "description": "Project URL.",
      "readOnly": true
    },
    "id": {
      "type": "string",
      "description": "Project ID.",
      "readOnly": true
    },
    "key": {
      "type": "string",
      "description": "Project key."
    },
    "description": {
      "type": "string",
      "description": "Description."
    },
    "lead": {
      "$ref": "#schema-userbean",
      "description": "Project lead object.",
      "readOnly": true
    },
    "url": {
      "type": "string",
      "description": "Project URL."
    },
    "assigneeType": {
      "type": "string",
      "description": "Default assignee type."
    },
    "components": {
      "type": "array",
      "items": {
        "$ref": "#schema-componentbean"
      },
      "description": "Components khi expanded/returned.",
      "readOnly": true
    },
    "issueTypes": {
      "type": "array",
      "items": {
        "$ref": "#schema-issuetypebean"
      },
      "description": "Issue types.",
      "readOnly": true
    },
    "versions": {
      "type": "array",
      "items": {
        "$ref": "#schema-versionbean"
      },
      "description": "Versions.",
      "readOnly": true
    },
    "name": {
      "type": "string",
      "description": "Project name."
    },
    "roles": {
      "type": "object",
      "additionalProperties": {
        "type": "string"
      },
      "description": "Role name → URL.",
      "readOnly": true
    },
    "avatarUrls": {
      "type": "object",
      "description": "Avatar size → URL.",
      "readOnly": true
    },
    "projectCategory": {
      "$ref": "#schema-projectcategorybean",
      "readOnly": true,
      "description": "Project category."
    },
    "projectTypeKey": {
      "type": "string",
      "description": "Project type, ví dụ `software`."
    },
    "archived": {
      "type": "boolean",
      "description": "Archive state.",
      "readOnly": true
    },
    "projectKeys": {
      "type": "array",
      "items": {
        "type": "string"
      },
      "description": "Historical project keys khi expand.",
      "readOnly": true
    }
  }
}
```

<a id="schema-componentbean"></a>
### 15.12 ComponentBean

```json
{
  "type": "object",
  "properties": {
    "self": {
      "type": "string",
      "format": "uri",
      "description": "Component URL.",
      "readOnly": true
    },
    "id": {
      "type": "string",
      "description": "Component ID.",
      "readOnly": true
    },
    "name": {
      "type": "string",
      "description": "Component name.",
      "readOnly": true
    },
    "description": {
      "type": "string",
      "description": "Description."
    },
    "lead": {
      "$ref": "#schema-userbean",
      "description": "Component lead."
    },
    "assigneeType": {
      "type": "string",
      "description": "Configured assignee type.",
      "readOnly": true
    },
    "assignee": {
      "$ref": "#schema-userbean",
      "description": "Resolved assignee."
    },
    "realAssigneeType": {
      "type": "string",
      "description": "Effective assignee type."
    },
    "realAssignee": {
      "$ref": "#schema-userbean",
      "description": "Effective assignee."
    },
    "isAssigneeTypeValid": {
      "type": "boolean",
      "description": "Configured assignee hợp lệ."
    },
    "project": {
      "type": "string",
      "description": "Project key/name representation."
    },
    "projectId": {
      "type": "integer",
      "description": "Project ID."
    }
  }
}
```

<a id="schema-versionbean"></a>
### 15.13 VersionBean

```json
{
  "type": "object",
  "properties": {
    "self": {
      "type": "string",
      "format": "uri",
      "description": "Version URL.",
      "readOnly": true
    },
    "id": {
      "type": "string",
      "description": "Version ID.",
      "readOnly": true
    },
    "description": {
      "type": "string",
      "description": "Description."
    },
    "name": {
      "type": "string",
      "description": "Version name."
    },
    "archived": {
      "type": "boolean",
      "description": "Archived flag."
    },
    "released": {
      "type": "boolean",
      "description": "Released flag."
    },
    "startDate": {
      "type": "string",
      "format": "date",
      "description": "Start date."
    },
    "releaseDate": {
      "type": "string",
      "format": "date",
      "description": "Release date."
    },
    "overdue": {
      "type": "boolean",
      "description": "Overdue flag.",
      "readOnly": true
    },
    "userStartDate": {
      "type": "string",
      "description": "Formatted start date.",
      "readOnly": true
    },
    "userReleaseDate": {
      "type": "string",
      "description": "Formatted release date.",
      "readOnly": true
    },
    "project": {
      "type": "string",
      "description": "Project key/id representation.",
      "readOnly": true
    },
    "projectId": {
      "type": "integer",
      "description": "Project ID.",
      "readOnly": true
    },
    "moveUnfixedIssuesTo": {
      "type": "string",
      "format": "uri",
      "description": "Target version reference in some operations."
    }
  }
}
```

<a id="schema-fieldbean"></a>
### 15.14 FieldBean

```json
{
  "type": "object",
  "properties": {
    "id": {
      "type": "string",
      "description": "Field ID, ví dụ `summary` hoặc `customfield_10500`.",
      "readOnly": true
    },
    "name": {
      "type": "string",
      "description": "Display name."
    },
    "custom": {
      "type": "boolean",
      "description": "Có phải custom field.",
      "readOnly": true
    },
    "orderable": {
      "type": "boolean",
      "description": "Field có order/update semantics.",
      "readOnly": true
    },
    "navigable": {
      "type": "boolean",
      "description": "Field có navigable.",
      "readOnly": true
    },
    "searchable": {
      "type": "boolean",
      "description": "Field có searchable.",
      "readOnly": true
    },
    "clauseNames": {
      "type": "array",
      "items": {
        "type": "string"
      },
      "description": "JQL clause names.",
      "readOnly": true
    },
    "schema": {
      "$ref": "#schema-jsontypebean",
      "readOnly": true,
      "description": "Field JSON schema."
    }
  }
}
```

<a id="schema-jsontypebean"></a>
### 15.15 JsonTypeBean

```json
{
  "type": "object",
  "properties": {
    "type": {
      "type": "string",
      "description": "JSON type."
    },
    "items": {
      "type": "string",
      "description": "Element type nếu array."
    },
    "system": {
      "type": "string",
      "description": "System field key."
    },
    "custom": {
      "type": "string",
      "description": "Custom field type module key."
    },
    "customId": {
      "type": "integer",
      "description": "Numeric custom field ID."
    }
  }
}
```

<a id="schema-issuetypebean"></a>
### 15.16 IssueTypeBean

```json
{
  "type": "object",
  "properties": {
    "self": {
      "type": "string",
      "format": "uri",
      "description": "Issue type URL.",
      "readOnly": true
    },
    "id": {
      "type": "string",
      "description": "Issue type ID.",
      "readOnly": true
    },
    "description": {
      "type": "string",
      "description": "Description."
    },
    "iconUrl": {
      "type": "string",
      "format": "uri",
      "description": "Icon."
    },
    "name": {
      "type": "string",
      "description": "Name.",
      "readOnly": true
    },
    "subtask": {
      "type": "boolean",
      "description": "Có phải sub-task type.",
      "readOnly": true
    },
    "avatarId": {
      "type": "integer",
      "description": "Avatar ID."
    }
  }
}
```

<a id="schema-prioritybean"></a>
### 15.17 PriorityBean

```json
{
  "type": "object",
  "properties": {
    "self": {
      "type": "string",
      "format": "uri",
      "description": "Priority URL.",
      "readOnly": true
    },
    "statusColor": {
      "type": "string",
      "description": "UI color.",
      "readOnly": true
    },
    "description": {
      "type": "string",
      "description": "Description."
    },
    "iconUrl": {
      "type": "string",
      "format": "uri",
      "description": "Icon."
    },
    "name": {
      "type": "string",
      "description": "Priority name.",
      "readOnly": true
    },
    "id": {
      "type": "string",
      "description": "Priority ID.",
      "readOnly": true
    }
  }
}
```

<a id="schema-resolutionbean"></a>
### 15.18 ResolutionBean

```json
{
  "type": "object",
  "properties": {
    "self": {
      "type": "string",
      "format": "uri",
      "description": "Resolution URL.",
      "readOnly": true
    },
    "id": {
      "type": "string",
      "description": "Resolution ID.",
      "readOnly": true
    },
    "description": {
      "type": "string",
      "description": "Description."
    },
    "name": {
      "type": "string",
      "description": "Resolution name.",
      "readOnly": true
    }
  }
}
```

<a id="schema-issuecreateresponse"></a>
### 15.19 IssueCreateResponse

```json
{
  "type": "object",
  "properties": {
    "id": {
      "type": "string",
      "readOnly": true,
      "description": "Internal issue ID."
    },
    "key": {
      "type": "string",
      "readOnly": true,
      "description": "Issue key."
    },
    "self": {
      "type": "string",
      "format": "uri",
      "readOnly": true,
      "description": "REST URL của issue."
    }
  },
  "required": [
    "id",
    "key",
    "self"
  ]
}
```

<a id="schema-errorcollection"></a>
### 15.20 ErrorCollection

```json
{
  "type": "object",
  "properties": {
    "errorMessages": {
      "type": "array",
      "items": {
        "type": "string"
      },
      "readOnly": true,
      "description": "General error messages."
    },
    "errors": {
      "type": "object",
      "additionalProperties": {
        "type": "string"
      },
      "readOnly": true,
      "description": "Field name/ID → validation message."
    }
  }
}
```

<a id="schema-issuecreateerror"></a>
### 15.21 IssueCreateError

```json
{
  "type": "object",
  "properties": {
    "failedElementNumber": {
      "type": "integer",
      "readOnly": true,
      "description": "Index của phần tử create thất bại."
    },
    "status": {
      "type": "integer",
      "readOnly": true,
      "description": "HTTP-like status cho phần tử."
    },
    "elementErrors": {
      "$ref": "#schema-errorcollection",
      "description": "Error detail của phần tử."
    }
  }
}
```

<a id="schema-issuescreateresponse"></a>
### 15.22 IssuesCreateResponse

```json
{
  "type": "object",
  "properties": {
    "issues": {
      "type": "array",
      "items": {
        "$ref": "#schema-issuecreateresponse"
      },
      "readOnly": true
    },
    "errors": {
      "type": "array",
      "items": {
        "$ref": "#schema-issuecreateerror"
      },
      "readOnly": true
    }
  }
}
```

<a id="schema-transitionbean"></a>
### 15.23 TransitionBean

```json
{
  "type": "object",
  "properties": {
    "id": {
      "type": "string",
      "description": "Transition ID."
    },
    "name": {
      "type": "string",
      "readOnly": true,
      "description": "Transition name."
    },
    "to": {
      "$ref": "#schema-statusbean",
      "readOnly": true,
      "description": "Destination status."
    },
    "hasScreen": {
      "type": "boolean",
      "readOnly": true
    },
    "isGlobal": {
      "type": "boolean",
      "readOnly": true
    },
    "isInitial": {
      "type": "boolean",
      "readOnly": true
    },
    "isConditional": {
      "type": "boolean",
      "readOnly": true
    },
    "fields": {
      "type": "object",
      "additionalProperties": {
        "$ref": "#schema-fieldmetabean"
      },
      "readOnly": true,
      "description": "Transition-screen field metadata when expanded."
    }
  }
}
```

<a id="schema-fieldmetabean"></a>
### 15.24 FieldMetaBean

```json
{
  "type": "object",
  "properties": {
    "required": {
      "type": "boolean",
      "readOnly": true
    },
    "schema": {
      "$ref": "#schema-jsontypebean",
      "readOnly": true
    },
    "name": {
      "type": "string",
      "readOnly": true
    },
    "key": {
      "type": "string",
      "readOnly": true
    },
    "autoCompleteUrl": {
      "type": "string",
      "format": "uri",
      "readOnly": true
    },
    "hasDefaultValue": {
      "type": "boolean",
      "readOnly": true
    },
    "operations": {
      "type": "array",
      "items": {
        "type": "string"
      },
      "readOnly": true
    },
    "allowedValues": {
      "type": "array",
      "items": {},
      "readOnly": true
    },
    "defaultValue": {
      "readOnly": true
    }
  }
}
```

<a id="schema-editmetabean"></a>
### 15.25 EditMetaBean

```json
{
  "type": "object",
  "properties": {
    "fields": {
      "type": "object",
      "additionalProperties": {
        "$ref": "#schema-fieldmetabean"
      },
      "readOnly": true,
      "description": "Field ID → edit metadata."
    }
  }
}
```

<a id="schema-changeitembean"></a>
### 15.26 ChangeItemBean

```json
{
  "type": "object",
  "properties": {
    "field": {
      "type": "string",
      "readOnly": true
    },
    "fieldtype": {
      "type": "string",
      "readOnly": true
    },
    "fieldId": {
      "type": "string",
      "readOnly": true
    },
    "from": {
      "type": "string",
      "readOnly": true
    },
    "fromString": {
      "type": "string",
      "readOnly": true
    },
    "to": {
      "type": "string",
      "readOnly": true
    },
    "toString": {
      "type": "string",
      "readOnly": true
    }
  }
}
```

<a id="schema-changehistorybean"></a>
### 15.27 ChangeHistoryBean

```json
{
  "type": "object",
  "properties": {
    "id": {
      "type": "string",
      "readOnly": true
    },
    "author": {
      "$ref": "#schema-userbean",
      "readOnly": true
    },
    "created": {
      "type": "string",
      "format": "date-time",
      "readOnly": true
    },
    "items": {
      "type": "array",
      "items": {
        "$ref": "#schema-changeitembean"
      },
      "readOnly": true
    },
    "historyMetadata": {
      "$ref": "#schema-historymetadata",
      "readOnly": true
    }
  }
}
```

<a id="schema-changelogbean"></a>
### 15.28 ChangelogBean

```json
{
  "type": "object",
  "properties": {
    "startAt": {
      "type": "integer",
      "readOnly": true
    },
    "maxResults": {
      "type": "integer",
      "readOnly": true
    },
    "total": {
      "type": "integer",
      "readOnly": true
    },
    "histories": {
      "type": "array",
      "items": {
        "$ref": "#schema-changehistorybean"
      },
      "readOnly": true
    }
  }
}
```

<a id="schema-searchresultsbean"></a>
### 15.29 SearchResultsBean

```json
{
  "type": "object",
  "properties": {
    "expand": {
      "type": "string",
      "readOnly": true
    },
    "startAt": {
      "type": "integer",
      "readOnly": true
    },
    "maxResults": {
      "type": "integer",
      "readOnly": true
    },
    "total": {
      "type": "integer",
      "readOnly": true
    },
    "issues": {
      "type": "array",
      "items": {
        "$ref": "#schema-issuebean"
      },
      "readOnly": true
    },
    "names": {
      "type": "object",
      "additionalProperties": {
        "type": "string"
      },
      "readOnly": true
    },
    "schema": {
      "type": "object",
      "additionalProperties": {
        "$ref": "#schema-jsontypebean"
      },
      "readOnly": true
    }
  }
}
```

<a id="schema-projectidentity"></a>
### 15.30 ProjectIdentity

```json
{
  "type": "object",
  "properties": {
    "id": {
      "type": "string",
      "readOnly": true
    },
    "key": {
      "type": "string",
      "readOnly": true
    },
    "self": {
      "type": "string",
      "format": "uri",
      "readOnly": true
    }
  }
}
```

<a id="schema-projectcategorybean"></a>
### 15.31 ProjectCategoryBean

```json
{
  "type": "object",
  "properties": {
    "self": {
      "type": "string",
      "format": "uri",
      "readOnly": true
    },
    "id": {
      "type": "string",
      "readOnly": true
    },
    "name": {
      "type": "string",
      "readOnly": true
    },
    "description": {
      "type": "string",
      "readOnly": true
    }
  }
}
```

<a id="schema-historymetadataparticipant"></a>
### 15.32 HistoryMetadataParticipant

```json
{
  "type": "object",
  "properties": {
    "id": {
      "type": "string"
    },
    "type": {
      "type": "string"
    },
    "displayName": {
      "type": "string"
    },
    "displayNameKey": {
      "type": "string"
    },
    "url": {
      "type": "string",
      "format": "uri"
    },
    "avatarUrl": {
      "type": "string",
      "format": "uri"
    }
  }
}
```

<a id="schema-fieldoperation"></a>
### 15.33 FieldOperation

```json
{
  "type": "object",
  "description": "Một Jira field update operation. Mỗi operation object thường chứa đúng một operation key.",
  "properties": {
    "set": {
      "description": "Replace/set field value."
    },
    "add": {
      "description": "Add value/item."
    },
    "remove": {
      "description": "Remove value/item."
    },
    "edit": {
      "description": "Edit operation when supported."
    },
    "copy": {
      "description": "Copy operation when supported."
    }
  }
}
```

<a id="schema-issueupdatebean"></a>
### 15.34 IssueUpdateBean

```json
{
  "type": "object",
  "properties": {
    "fields": {
      "type": "object",
      "additionalProperties": {},
      "description": "Dynamic Jira field map."
    },
    "update": {
      "type": "object",
      "additionalProperties": {
        "type": "array",
        "items": {
          "$ref": "#schema-fieldoperation"
        }
      },
      "description": "Field update operations."
    },
    "transition": {
      "$ref": "#schema-transitionbean"
    },
    "properties": {
      "type": "array",
      "items": {
        "$ref": "#schema-entitypropertybean"
      }
    },
    "historyMetadata": {
      "$ref": "#schema-historymetadata"
    }
  }
}
```

<a id="schema-roleactorbean"></a>
### 15.35 RoleActorBean

```json
{
  "type": "object",
  "properties": {
    "id": {
      "type": [
        "integer",
        "string"
      ],
      "readOnly": true,
      "description": "Role actor ID."
    },
    "displayName": {
      "type": "string",
      "readOnly": true
    },
    "type": {
      "type": "string",
      "readOnly": true
    },
    "name": {
      "type": "string",
      "readOnly": true
    },
    "avatarUrl": {
      "type": "string",
      "format": "uri",
      "readOnly": true
    }
  }
}
```

## 16. Implementation Notes

Không hard-code các ID sau giữa environments:

```text
project.id
issuetype.id
status.id
transition.id
priority.id
resolution.id
customfield_XXXXX
versionId
componentId
projectRoleId
```

Nên discovery metadata ở runtime hoặc sync/cache metadata có invalidation rõ ràng.

---

## 17. Nguồn chính thức Atlassian

- Jira Data Center REST API 10.7 (`v10007`): https://developer.atlassian.com/server/jira/platform/rest/v10007/intro/
- Jira 10.7 REST API groups: https://developer.atlassian.com/server/jira/platform/rest/v10007/api-group-index/
- Personal Access Tokens: https://developer.atlassian.com/server/jira/platform/personal-access-token/

> Lưu ý: Atlassian search index đôi khi trả trang schema của adjacent 10.x version (`v10002`, `v10005`) cho cùng DTO. Target/source-of-truth của tài liệu này vẫn là Jira line `10.7.x` và REST reference `v10007`; khi implementation cần field ít dùng, hãy kiểm tra trực tiếp OpenAPI/Postman của operation trong `v10007`.
