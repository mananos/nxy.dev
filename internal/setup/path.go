package setup

import (
	"fmt"
	"strings"
)

// PathOpts feed PathPlan. ShimPath is the stable shim (~/.nxy/bin/nxy.cmd), Home the OS home.
type PathOpts struct {
	Platform string
	ShimPath string
	Home     string
}

// shq quotes s for sh with single quotes.
func shq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// psq quotes s for PowerShell with single quotes.
func psq(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// PathPlan is what makes `nxy` resolvable in the user's terminals. Linux and macOS: a 2-line script
// in ~/.local/bin that runs the stable shim with sh (rewritten every time; it does not follow the
// version, the shim updates itself). Windows: the shim's folder is added to the user's Path, read
// from the registry unexpanded so %VAR% entries survive.
func PathPlan(o PathOpts) Plan {
	var step Step
	if o.Platform == "win32" {
		dir := o.ShimPath
		if i := strings.LastIndexAny(dir, `\/`); i >= 0 {
			dir = dir[:i]
		}
		cmd := `$k=[Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment',$true); ` +
			`$p=[string]$k.GetValue('Path','',[Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames); ` +
			`$d=` + psq(dir) + `; ` +
			`if((($p -split ';') | ForEach-Object { $_.TrimEnd('\') }) -notcontains $d.TrimEnd('\')) { ` +
			`$n=$d; if($p){ $n=$p.TrimEnd(';')+';'+$d }; ` +
			`$k.SetValue('Path',$n,[Microsoft.Win32.RegistryValueKind]::ExpandString) }; ` +
			`$k.Close(); [Environment]::SetEnvironmentVariable('NXY_PATH_REFRESH',$null,'User')`
		step = Step{
			Display: `powershell -NoProfile -Command ` + psq(cmd),
			File:    "powershell",
			Args:    []string{"-NoProfile", "-Command", cmd},
			Source:  "nxy setup run path",
		}
	} else {
		dir := `"$HOME/.local/bin"`
		if o.Home != "" {
			dir = shq(strings.TrimRight(o.Home, "/") + "/.local/bin")
		}
		script := fmt.Sprintf(`mkdir -p %s && printf '%%s\n' '#!/bin/sh' %s > %s/nxy && chmod 755 %s/nxy`,
			dir, shq(`exec sh `+shq(o.ShimPath)+` "$@"`), dir, dir)
		step = Step{Display: script, File: "sh", Args: []string{"-c", script}, Source: "nxy setup run path"}
	}
	return Plan{Tool: "path", Action: "install", OS: o.Platform, Steps: []Step{step}, Removes: []Step{}, Manual: []string{}}
}

// ShellPathOpts feed ShellPathPlan. Dir is the folder of the launchers of the installed shell,
// Home the OS home. Remove takes the folder out.
type ShellPathOpts struct {
	Platform string
	Dir      string
	Home     string
	Remove   bool
}

// ShellPathMark ends the line of a profile that nxy wrote for the installed shell.
const ShellPathMark = "# nxy shell"

// ShellPathPlan puts the folder of the installed shell first: in the user's Path on Windows, and
// elsewhere with a marked line in the profiles of sh, bash, zsh and fish. It leaves every other
// entry as it was, the one of the plugin and ~/.local/bin/nxy among them.
func ShellPathPlan(o ShellPathOpts) Plan {
	action := "install"
	if o.Remove {
		action = "remove"
	}
	var step Step
	if o.Platform == "win32" {
		list := `(@($d)+$r) -join ';'`
		if o.Remove {
			list = `$r -join ';'`
		}
		cmd := `$k=[Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment',$true); ` +
			`$p=[string]$k.GetValue('Path','',[Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames); ` +
			`$d=` + psq(o.Dir) + `; ` +
			`$r=@($p -split ';' | Where-Object { $_ -and ($_.TrimEnd('\') -ne $d.TrimEnd('\')) }); ` +
			`$n=` + list + `; ` +
			`if($n -cne $p){ $k.SetValue('Path',$n,[Microsoft.Win32.RegistryValueKind]::ExpandString) }; ` +
			`$k.Close(); [Environment]::SetEnvironmentVariable('NXY_PATH_REFRESH',$null,'User')`
		step = Step{
			Display: `powershell -NoProfile -Command ` + psq(cmd),
			File:    "powershell",
			Args:    []string{"-NoProfile", "-Command", cmd},
		}
	} else {
		script := shellProfiles(o)
		step = Step{Display: script, File: "sh", Args: []string{"-c", script}}
	}
	step.Source = "nxy update --setup"
	return Plan{Tool: "path", Action: action, OS: o.Platform, Steps: []Step{step}, Removes: []Step{}, Manual: []string{}}
}

// shellProfiles is the script of sh that writes or removes the marked line. .bash_profile and
// .bash_login are only touched when they are there: making one would hide .profile.
func shellProfiles(o ShellPathOpts) string {
	home := strings.TrimRight(o.Home, "/")
	at := func(name string) string { return shq(home + "/" + name) }
	sh := "export PATH=" + shq(o.Dir) + `:"$PATH" ` + ShellPathMark
	fishDir := strings.ReplaceAll(strings.ReplaceAll(o.Dir, `\`, `\\`), "'", `\'`)
	fish := "set -gx PATH '" + fishDir + "' $PATH " + ShellPathMark

	// drop takes the marked lines out of $1, and the file if nothing else was in it. It is
	// written in place, so a link stays a link.
	script := `set -e
drop() {
  if [ ! -f "$1" ] || ! grep -q '` + ShellPathMark + `$' "$1"; then return 0; fi
  { grep -v '` + ShellPathMark + `$' "$1" || [ $? = 1 ]; } > "$1.nxy"
  cat "$1.nxy" > "$1"
  rm -f "$1.nxy"
  if [ ! -s "$1" ]; then rm -f "$1"; fi
}
add() {
  if [ -f "$1" ] && grep -qxF -e "$2" "$1"; then return 0; fi
  drop "$1"
  if [ -s "$1" ] && [ -n "$(tail -c 1 "$1")" ]; then echo >> "$1"; fi
  printf '%s\n' "$2" >> "$1"
}
`
	line := func(name, text string) {
		if o.Remove {
			script += "drop " + at(name) + "\n"
		} else {
			script += "add " + at(name) + " " + shq(text) + "\n"
		}
	}
	for _, name := range []string{".profile", ".bashrc", ".zshrc"} {
		line(name, sh)
	}
	for _, name := range []string{".bash_profile", ".bash_login"} {
		script += "if [ -f " + at(name) + " ]; then\n"
		line(name, sh)
		script += "fi\n"
	}
	const conf = ".config/fish/conf.d"
	if !o.Remove {
		script += "mkdir -p " + at(conf) + "\n"
	}
	line(conf+"/nxy-shell.fish", fish)
	return script
}
