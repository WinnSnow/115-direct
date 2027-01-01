package notice

// Message always carries a complete text receipt, even for channels that
// can display the artwork of a single identified work.
type Message struct {
	Title, Body string
	Artwork     Artwork
}

func (m Message) Text() string { return Text(m.Title, m.Body) }

type Artwork struct {
	Kind, Label              string
	TMDBID                   int64
	PosterPath, BackdropPath string
}
