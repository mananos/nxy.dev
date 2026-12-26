package input

import "github.com/mananos/nxy.dev/v2/internal/chat"

// Draft is a message of the box: its text, with the tag of each image where it
// goes, and the images in the order of their tags. The zero value is empty.
type Draft struct {
	Text   string
	Images []Placed
}

// Placed is an image and the bytes of a text its tag takes, from At to End.
// Whatever else of the text looks like a tag is only text.
type Placed struct {
	chat.Image
	At, End int
	// Unseen: the model in use does not see it, set on what is drawn.
	Unseen bool
	// CtrlVTaken: the terminal keeps Ctrl+V for its own paste, set the same way.
	CtrlVTaken bool
	// Opens: Ctrl+G opens this one, set the same way.
	Opens bool
}
