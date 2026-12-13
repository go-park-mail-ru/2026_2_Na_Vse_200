package auth

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mailru/easyjson"
	"github.com/mailru/easyjson/jlexer"
)

//go:generate go run github.com/mailru/easyjson/easyjson -pkg -output_filename auth_easyjson.go .

//easyjson:json
type signupRequest struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	DisplayName string `json:"display_name"`
}

//easyjson:json
type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type signupRequestJSON signupRequest
type loginRequestJSON loginRequest

func decodeRequest(body io.Reader, dst easyjson.Unmarshaler, compatible any) error {
	var data json.RawMessage
	if err := json.NewDecoder(body).Decode(&data); err != nil {
		return err
	}
	// Сохраняем обработку Unicode и имён полей в другом регистре из encoding/json.
	if utf8.Valid(data) && bytes.IndexByte(data, '\\') == -1 && canonicalRequestKeys(data) {
		if err := easyjson.Unmarshal(data, dst); err == nil {
			return nil
		}
	}
	return json.Unmarshal(data, compatible)
}

func canonicalRequestKeys(data []byte) bool {
	lexer := jlexer.Lexer{Data: data}
	if !lexer.IsDelim('{') {
		return false
	}
	lexer.Delim('{')
	for lexer.Ok() && !lexer.IsDelim('}') {
		key := lexer.UnsafeFieldName(true)
		if strings.IndexFunc(key, func(r rune) bool {
			return r > unicode.MaxASCII || 'A' <= r && r <= 'Z'
		}) >= 0 {
			return false
		}
		lexer.WantColon()
		lexer.SkipRecursive()
		lexer.WantComma()
	}
	return lexer.Ok()
}
