---
name: go-http
description: Добавление, изменение и ревью HTTP-обработчиков Go на net/http. Применять для маршрутов ServeMux, валидации запроса, JSON-ответов, middleware и тестов через httptest.
---

# HTTP-обработчики на Go

## Как добавить или изменить ручку

1. Найди аналогичный обработчик и сверяй метод, путь, поля запроса и ответа, статусы и коды ошибок с действующим контрактом.
2. Создай обработчик с явно переданными зависимостями. На Go 1.22 и новее `ServeMux` поддерживает шаблоны вида `GET /api/v1/documents/{id}`. Регистрируй маршрут и подключай зависимости в принятых точках сборки.
3. Читай параметры через `r.PathValue("id")` и `r.URL.Query()`. Проверяй формат ID, параметры пагинации и тип тела. Ограничивай размер JSON и multipart до чтения.
4. Передавай `r.Context()` сценарию или клиентскому адаптеру. Бизнес-правила живут в usecase, SQL — в репозитории. Подключай принятую аутентификацию и CSRF для нужных маршрутов. Проверку права на конкретный объект выполняй на сервере.
5. Используй общий код записи ответов и ошибок. Сопоставляй предметные ошибки со статусами через `errors.Is/As`. Внутренние ошибки логируй с данными операции из контекста и возвращай безопасное сообщение.
6. Проверяй успешные и ошибочные ответы через `httptest`. Для проверки выбора маршрута и `PathValue` проводи запрос через роутер. Для аутентификации или CSRF подключай соответствующую цепочку middleware.

## Скелет сервера

```go
type Handlers struct {           // зависимости хендлеров — полями
	documents *DocumentStore
}

func main() {
	h := &Handlers{documents: NewDocumentStore()}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/documents/{id}", h.DocumentByID)

	server := &http.Server{
		Addr:         ":8080",
		Handler:      withCORS(withLogging(withRecover(mux))),
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
	}
	log.Println("starting server at :8080")
	log.Fatal(server.ListenAndServe())
}
```

- Для сервера задай собственный `http.Server`, явный handler и таймауты. `nil` в `ListenAndServe` подключает глобальный `DefaultServeMux`.
- Хендлеры с зависимостями удобно реализовать методами структуры.
- Шаблон `GET /api/v1/documents/{id}` связывает HTTP-метод с путём. Параметр доступен через `r.PathValue("id")`. Шаблон без метода допускает все методы, а статический путь с завершающим `/` сопоставляется с поддеревом.
- Ошибку `ListenAndServe` не игнорировать.

## Хендлер

```go
func (h *Handlers) DocumentByID(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad id")
		return // без return выполнение продолжится и будет второй ответ
	}

	document, err := h.documents.ByID(r.Context(), id)
	if errors.Is(err, ErrDocumentNotFound) {
		writeError(w, http.StatusNotFound, "document not found")
		return
	}
	if err != nil {
		log.Printf("document by id: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	writeJSON(w, http.StatusOK, document)
}
```

Правила:
- Один запрос — один ответ. После `http.Error`/`writeError` всегда `return`.
- Порядок: заголовки → `WriteHeader(code)` → тело. После первой записи статус поменять нельзя, а без `WriteHeader` уйдёт `200`.
- Для ошибок выставляй статус явно. Иначе первая запись тела даст HTTP 200.
- Хендлер: разобрать запрос → провалидировать → вызвать логику → отдать ответ. Отделяй бизнес-логику от типов HTTP, чтобы тестировать её напрямую.
- Внутреннюю ошибку логировать у себя, клиенту отдавать общее сообщение без деталей БД и путей.
- Каждый хендлер работает в своей горутине: общие данные — только через хранилище с мьютексом (см. `go-concurrency`).

## JSON

Упрощённый пример JSON-ответа. В приложении используй его действующий формат ошибок.

```go
func writeJSON(w http.ResponseWriter, code int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		log.Printf("encode response: %v", err)
	}
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
```

Чтение тела:

```go
r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // защита от гигантского запроса
var in LoginRequest
if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
	writeError(w, http.StatusBadRequest, "invalid json")
	return
}
```

- Проверяй ошибки `Decode` и `Unmarshal`.
- Используй теги `json:"document_id"`, `json:"-"` и `omitempty` по контракту. Неэкспортируемые поля кодек игнорирует.
- Раздельные структуры запроса и ответа помогают исключить пароли и служебные поля из ответа.
- Для известной схемы используй типизированные структуры. Для нестандартного представления реализуй `MarshalJSON` и `UnmarshalJSON` на своём типе.

## Статика и HTML

```go
mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.Dir("./static"))))
```

- Выделяй под `FileServer` каталог только с публичными файлами. Весь доступный каталог может быть выдан клиенту.
- Для HTML используй `html/template` с контекстным экранированием. Разбирай шаблоны при старте.

## Middleware

```go
func withRecover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				log.Printf("panic: %v", err)
				writeError(w, http.StatusInternalServerError, "internal error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
```

- Обёртка вокруг `http.Handler`; оборачивают сам `mux`. Подключай recover, логирование, CORS и проверку сессии по требованиям маршрутов. См. `go-api-auth`.
- При изменении порядка middleware сохраняй контекст запроса в логах и учёт итоговых статусов в метриках.
- Данные для следующих слоёв (например, ID пользователя) класть в `r.Context()` со своим типом ключа, а не в глобальную переменную.

## HTTP-клиент

Понадобится, когда бэк сам ходит в чужой сервис:

- Свой `&http.Client{Timeout: ...}`, а не `http.DefaultClient` и не `http.Get`: у них нет таймаута, запрос может висеть вечно.
- После успешного запроса закрывай `resp.Body`.
- Проверять `resp.StatusCode`, а не только `err`.

## Тесты хендлеров

```go
req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/1", nil)
w := httptest.NewRecorder()

mux.ServeHTTP(w, req)

if w.Code != http.StatusOK {
	t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
}
```

- `httptest.NewRequest` и `httptest.NewRecorder` позволяют проверить обработчик в процессе теста. Если нужны параметры пути, передавай запрос в `mux.ServeHTTP`.
- Проверяй статус и значимые поля разобранного JSON. Порядок полей и пробелы могут меняться.
- Проверяй ошибки формата, обязательных полей, отсутствующего объекта и отсутствующей сессии, когда они относятся к ручке.
- `httptest.NewServer` подходит, чтобы проверить клиент реальным HTTP-запросом к тестовому серверу. Сравнение результата должно влиять на исход теста.

## Частые ошибки

| Ошибка | Что использовать |
|---|---|
| `http.HandleFunc(...)` + `ListenAndServe(":8080", nil)` | свой `ServeMux` и `http.Server` с таймаутами |
| Ошибка декодирования → `w.Write([]byte("{}"))` со статусом 200 | статус `400` и JSON с описанием ошибки |
| Текстовая ошибка в JSON API | общий JSON-ответ по контракту |
| Пароль в структуре без `json:"-"` | `json:"-"` и хранение только хеша |
| `text/template` в вебе | `html/template` |
| Игнорирование ошибки `ParseForm`, `Atoi` или `Unmarshal` | проверка ошибки и ответ по контракту |
