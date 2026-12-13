package terminal

type colour string

const (
	bold    colour = "1"
	grey    colour = "2"
	red     colour = "31"
	boldRed colour = "1;31"
	green   colour = "32"
	yellow  colour = "33"
	cyan    colour = "36"
)

func (s *Screen) paint(c colour, text string) string {
	if !s.colour || text == "" {
		return text
	}
	return "\x1b[" + string(c) + "m" + text + "\x1b[0m"
}
