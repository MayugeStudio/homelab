package main

import (
	"fmt"
	"os"

	"homelab/tools/internal/cli"
	"homelab/tools/internal/labdata"
	"homelab/tools/internal/repo"
)

func main() {
	command := cli.Command{Name: "labdata", Description: "正本とインベントリを検査する", Argument: "validate"}
	if _, code := command.Parse(os.Args[1:], os.Stdout, os.Stderr); code >= 0 {
		os.Exit(code)
	}
	if _, err := labdata.Load(repo.Root()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("正本とインベントリの検査に合格しました")
}
