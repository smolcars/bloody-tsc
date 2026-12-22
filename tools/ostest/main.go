// Command ostest prints the same with Go and translated to Blood, if the overlay packages are right.
// tools/ostest.sh runs both and compares.
package main

func main() {
	testSync()
	testChannels()
	testTime()
	testOS()
	testExec()
}
