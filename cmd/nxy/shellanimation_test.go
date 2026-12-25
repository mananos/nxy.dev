package main

import (
	"path/filepath"
	"testing"
)

func TestAnimationOff(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("NXY_HOME", home)
	if !shellAnimation(dir) {
		t.Error("it does not come on")
	}
	mustWrite(t, filepath.Join(home, "config.json"), `{"shell":{"animation":false}}`)
	if shellAnimation(dir) {
		t.Error("shell.animation=false is not taken")
	}
}

func TestSoundOff(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("NXY_HOME", home)
	if !shellSound(dir) {
		t.Error("it does not sound")
	}
	mustWrite(t, filepath.Join(home, "config.json"), `{"shell":{"sound":false}}`)
	if shellSound(dir) {
		t.Error("shell.sound=false is not taken")
	}
}
