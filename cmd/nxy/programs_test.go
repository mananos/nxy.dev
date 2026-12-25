package main

import "github.com/mananos/nxy.dev/v2/internal/programtest"

// The helpers of the tests that build and run programs.
type (
	github    = programtest.GitHub
	published = programtest.Release
)

var (
	repoRoot       = programtest.RepoRoot
	exeName        = programtest.ExeName
	goBuild        = programtest.GoBuild
	buildNxy       = programtest.BuildNxy
	buildInstalled = programtest.BuildInstalled
	runProgram     = programtest.RunProgram
	wantRun        = programtest.WantRun
	consoles       = programtest.Consoles
	userFolder     = programtest.UserFolder
	installShell   = programtest.InstallShell
	copyFile       = programtest.CopyFile
	tree           = programtest.Tree
	fakeGitHub     = programtest.FakeGitHub
	installLines   = programtest.InstallLines
)
