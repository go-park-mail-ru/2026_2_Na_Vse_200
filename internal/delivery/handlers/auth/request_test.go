package auth

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestDecodeLoginRequest(t *testing.T) {
	cases := []struct {
		name string
		body string
		want loginRequest
	}{
		{
			name: "обычный запрос с дополнительным полем",
			body: `{"email":"user@example.com","password":"secret","extra":{"enabled":true}}`,
			want: loginRequest{Email: "user@example.com", Password: "secret"},
		},
		{
			name: "поле в другом регистре обрабатывается в порядке JSON",
			body: `{"email":"old@example.com","EMAIL":"new@example.com","password":"secret"}`,
			want: loginRequest{Email: "new@example.com", Password: "secret"},
		},
		{
			name: "экранирование и первый объект в теле запроса",
			body: `{"email":"user@example.com","password":"back\\slash"} {}`,
			want: loginRequest{Email: "user@example.com", Password: `back\slash`},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got loginRequest
			if err := decodeRequest(strings.NewReader(tc.body), &got, (*loginRequestJSON)(&got)); err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("получено %+v, ожидалось %+v", got, tc.want)
			}
		})
	}
}

func TestDecodeLoginRequestReturnsTypeError(t *testing.T) {
	var got loginRequest
	err := decodeRequest(strings.NewReader(`{"email":false}`), &got, (*loginRequestJSON)(&got))
	var typeErr *json.UnmarshalTypeError
	if !errors.As(err, &typeErr) {
		t.Fatalf("получено %v, ожидалась ошибка типа поля JSON", err)
	}
}
