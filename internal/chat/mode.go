package chat

// Mode is how much of what the engine does is asked to the person.
type Mode string

// The modes.
const (
	ModeManual  Mode = "manual"  // asks before editing and before running commands
	ModeDynamic Mode = "dynamic" // does not ask for edits of the project nor common commands
	ModeYolo    Mode = "yolo"    // nor for git push, git rebase or opening a pull request
	ModeAuto    Mode = "auto"    // the model reviews each action before it runs
)

// ParseMode is the mode written in text; an empty or unknown one is ModeManual.
func ParseMode(text string) Mode {
	switch m := Mode(text); m {
	case ModeDynamic, ModeYolo, ModeAuto:
		return m
	}
	return ModeManual
}
