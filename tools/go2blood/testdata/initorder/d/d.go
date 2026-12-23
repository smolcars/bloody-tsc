package d

const N = 1

func say(s string) bool { println(s); return true }

var _ = say("variable of d")

func init() { println("d") }
