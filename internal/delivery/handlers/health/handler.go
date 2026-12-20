package health

import (
	"net/http"

	"2026_2_Na_Vse_200/internal/delivery/response"
)

//go:generate go run github.com/mailru/easyjson/easyjson -pkg -output_filename health_easyjson.go .

//easyjson:json
type healthResponse struct {
	Status string `json:"status"`
}

// Health отвечает на проверку доступности сервиса.
func Health(w http.ResponseWriter, r *http.Request) {
	response.WriteJSON(r.Context(), w, http.StatusOK, healthResponse{Status: "ok"})
}
