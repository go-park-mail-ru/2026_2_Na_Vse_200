package models

type ListeningTrack struct {
	Track     Track
	PlayCount int64
}

type ListeningArtist struct {
	Artist    Artist
	PlayCount int64
}

type ListeningTimeGroup struct {
	Weekday     int
	Hour        int
	ListeningMS int64
}

type ListeningStats struct {
	ListeningMS   int64
	PlayCount     int64
	UniqueTracks  int64
	UniqueArtists int64
	TopTracks     []ListeningTrack
	TopArtists    []ListeningArtist
	TimeGroups    []ListeningTimeGroup
}
