// Writes the shipped circuits (internal/demos) into circuits/ and the
// groups of the library into parts/ (or two other folders).
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Ruebennase/Deeptronics/internal/demos"
	"github.com/Ruebennase/Deeptronics/internal/graph"
)

func main() {
	dirs := []string{"circuits", "parts"}
	copy(dirs, os.Args[1:])
	bad := 0
	write := func(dir, name string, doc graph.Doc, err error) {
		if err == nil {
			err = os.MkdirAll(dir, 0o755)
		}
		if err == nil {
			data, _ := json.MarshalIndent(doc, "", " ")
			err = os.WriteFile(filepath.Join(dir, name+".json"), append(data, '\n'), 0o644)
		}
		if err != nil {
			fmt.Println(name+":", err)
			bad++
			return
		}
		fmt.Printf("%-28s %4d parts %4d wires\n", name, len(doc.Nodes), len(doc.Wires))
	}
	for _, d := range demos.All {
		doc, err := demos.Make(d)
		write(dirs[0], d.Name, doc, err)
	}
	for i, l := range demos.Library {
		doc, err := demos.MakeGroup(i)
		write(dirs[1], l.Name, doc, err)
	}
	if bad > 0 {
		os.Exit(1)
	}
}
