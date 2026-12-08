package app

import "testing"

func TestRPCMediaFileID(t *testing.T) {
	const oldID = "11111111-1111-4111-8111-111111111111"
	const newID = "22222222-2222-4222-8222-222222222222"
	const oldURL = "/api/v1/media/" + oldID
	for _, tt := range []struct{ name, id, url, want string }{
		{"new service", newID, "", newID},
		{"mixed versions", newID, oldURL, newID},
		{"old service", "", oldURL, oldID},
		{"no media", "", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := rpcMediaFileID(tt.id, tt.url)
			if got.String() != tt.want {
				t.Fatalf("ID = %q, want %q", got.String(), tt.want)
			}
		})
	}
}
