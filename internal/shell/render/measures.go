package render

// The measures of the layout: widths, heights, margins and caps, in cells and
// rows. They are all here, and there is only this layout.

// The screen has a margin around it, and in it a column with the conversation
// and, beside, the panel. As it gets smaller, the dog of the panel gets smaller,
// then there is none and then there is no panel.
const (
	panelFrom = 120 // cells of the screen from which there is a panel
	// tallFrom are the rows of a tall screen: a question has air around it.
	tallFrom = 36

	mostPanel = 48 // the most cells the panel takes
	// panelGap are the cells between the column and the leash, and panelAround
	// those of the panel that are not what hangs from it: the gap, the leash, what
	// joins it and a space.
	panelGap    = 4
	panelAround = panelGap + 3
	// panelDogFrom is the biggest drawing of the dog the panel takes, of those of
	// Dogs, 0 being the big one: there it goes up to the medium one.
	panelDogFrom = 1

	// readingWidth is the most cells a line of the conversation takes.
	readingWidth = 100

	wideMargin, narrowMargin = 3, 2 // cells at each side, with a panel and without
	marginFrom               = 40   // cells from which there is a margin at the sides
	marginFromHeight         = 16   // and rows from which there is a margin at all
)

// The header: cells between the mark and the project.
const markGap = 4

// The conversation.
const (
	// talkMargin are the cells at the left of the conversation, where the bar of
	// what is lit goes.
	talkMargin = 2
	// outputLines is how much of what a step says is shown while it is folded: the
	// end of the output of a command, which is where it says how it went, the start
	// of what a search found, and the lines an edit changed once its turn is over.
	outputLines = 3
	// summaryMax keeps the line of a tool short whatever it was given, in runes.
	summaryMax = 200
	// cardRows is the most that is shown of the lines of an edit while its turn
	// goes on.
	cardRows = 20
	// columnGap are the cells left between two columns of a table, which is what
	// tells them apart.
	columnGap = 3
)

// The start.
const (
	homeWidth = 74 // the most cells of the column of the start
	besideGap = 4  // cells between the small dog and the name beside it
)

// The box of messages and what goes over it.
const (
	// compactBelow are the rows of a screen under which the box of messages is
	// only what is written: the conversation needs the rest.
	compactBelow = 10
	// The box takes up to a part of the height of the screen, in percent, and
	// never under these rows.
	boxPercent = 30
	boxLeast   = 5
	// listMost are the entries of a List in view.
	listMost = 5
	// menuMost are the most rows of the entries of a Menu to choose from, with
	// those of air among them.
	menuMost = 18
	// menuLeast are the rows a Menu keeps at the start in a low window, over the
	// room left to the name: frame, search, an entry and the keys.
	menuLeast = 5
	// The names of a Menu are in a column of a part of its width, up to these
	// cells, unless a name is longer: the mark of the one in use goes after it.
	menuColumnPart = 3
	menuColumnMost = 28
	// At the start in a low window, a list in the place of the box and the list
	// over it ask for these rows even with the name over them.
	boxListLeast  = 4
	homeListLeast = 3
)

// The window of a list, over the conversation.
const (
	windowWidth = 84 // the most cells it takes
	windowSide  = 4  // cells of air at each side of it
	windowAir   = 2  // rows of air over and under it
	// settingsWidth is the most that of /config takes, for its columns.
	settingsWidth = 93
	// roomyWidth and roomyHeight are the screen under which it takes all of it.
	roomyWidth, roomyHeight = 80, 24
)

// The question of trust.
const (
	questionMargin = 3  // cells left of the question, and between it and the dog
	questionColumn = 40 // the fewest cells the text takes beside the dog
)

// The memory.
const (
	// memoryIndent are the cells before what an item says, after its alias.
	memoryIndent = 7
	// memoryRoomy are the rows from which the memory keeps all its air, even if
	// its list has to be gone through.
	memoryRoomy = 16
)

// memoryLeast are the fewest rows of what the window of the memory shows,
// however little it has.
const memoryLeast = 10

// The help, in two columns: the keys and what each does.
const (
	helpIndent = 2 // cells before a key
	helpGap    = 3 // cells between the longest key and what it does
	// helpKeyMost are the most cells of the column of the keys, with that gap.
	helpKeyMost = 24
	// helpKeyPercent is how much of the width the keys take at most, unless a
	// word of one is longer.
	helpKeyPercent = 40
	// helpRightLeast are the fewest cells beside the keys: with less, what a key
	// does goes under it.
	helpRightLeast = 16
)
