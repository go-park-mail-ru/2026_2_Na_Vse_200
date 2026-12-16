package room

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"2026_2_Na_Vse_200/internal/models"
	"2026_2_Na_Vse_200/internal/usecase/partyroom"
)

type socketControlUseCase struct {
	UseCases
	input partyroom.Control
}

func (u *socketControlUseCase) Control(_ context.Context, _ string, _ models.UserID, input partyroom.Control) (partyroom.Snapshot, error) {
	u.input = input
	return partyroom.Snapshot{}, nil
}

func TestSocketControlPassesClientFields(t *testing.T) {
	const (
		lease  = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
		first  = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
		second = "cccccccc-cccc-cccc-cccc-cccccccccccc"
	)
	position := int32(1250)
	tests := []struct {
		name  string
		frame string
		want  partyroom.Control
	}{
		{
			name:  "playback",
			frame: `{"request_id":1,"action":"control","control":{"Action":"playback","Lease":"AAAAAAAA-AAAA-AAAA-AAAA-AAAAAAAAAAAA","Expected":"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb","Playing":true,"PositionMS":1250}}`,
			want:  partyroom.Control{Action: "playback", Lease: lease, Expected: first, Playing: true, PositionMS: &position},
		},
		{
			name:  "reorder",
			frame: `{"request_id":2,"action":"control","control":{"Action":"reorder","Lease":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa","Revision":7,"Order":["BBBBBBBB-BBBB-BBBB-BBBB-BBBBBBBBBBBB","cccccccc-cccc-cccc-cccc-cccccccccccc"]}}`,
			want:  partyroom.Control{Action: "reorder", Lease: lease, Revision: 7, Order: []string{first, second}},
		},
		{
			name:  "remove",
			frame: `{"request_id":3,"action":"control","control":{"Action":"remove","Item":"BBBBBBBB-BBBB-BBBB-BBBB-BBBBBBBBBBBB"}}`,
			want:  partyroom.Control{Action: "remove", Item: first},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var command socketCommand
			if err := json.Unmarshal([]byte(test.frame), &command); err != nil {
				t.Fatal(err)
			}
			useCase := &socketControlUseCase{}
			handler := New(t.Context(), useCase, nil, "")
			_, err := handler.socketAction(t.Context(), "room", partyroom.Actor{Account: "host", Host: true}, command)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(useCase.input, test.want) {
				t.Fatalf("control input = %+v, want %+v", useCase.input, test.want)
			}
		})
	}
}
