//go:build !windows || !setupinstaller

package main

import "fmt"

func main() {
	fmt.Println("Build Windows Setup.exe via ./build.sh (requires GOOS=windows -tags setupinstaller)")
}
