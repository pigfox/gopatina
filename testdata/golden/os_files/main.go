// os.Args and os.ReadFile: the arguments, a file read whole (the program
// itself), and the errors Go prints for a missing file, a directory and a
// name with a NUL byte or bytes that are not valid UTF-8.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Println(len(os.Args), len(os.Args[0]) > 0)
	data, err := os.ReadFile("/nonexistent-gopatina/file.txt")
	fmt.Println(len(data), err == nil)
	fmt.Println(err)
	fmt.Printf("%v|%s\n", err, err)
	data, err = os.ReadFile("/")
	fmt.Println(len(data), err)
	data, err = os.ReadFile("/dev/null")
	fmt.Println(len(data), err)
	_, err = os.ReadFile("a\x00b")
	fmt.Println(err)

	self, serr := os.ReadFile(os.Args[0])
	if serr != nil {
		fmt.Printf("%v\n", serr)
		return
	}
	fmt.Println(len(self) > 1000, self[0], self[1], self[2])
	name := string([]byte{'/', 'n', 'o', 'p', 'e', '/', 0xff, 'x'})
	_, berr := os.ReadFile(name)
	fmt.Printf("bytes: %v\n", berr)
	fmt.Fprintf(os.Stdout, "again: %s\n", berr)
	if berr != nil {
		fmt.Println("not nil")
	}
	fmt.Println(len(os.Args[1]))
}
