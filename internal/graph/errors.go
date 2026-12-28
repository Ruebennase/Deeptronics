package graph

import "fmt"

func errNoNode(id string) error      { return fmt.Errorf("no node %q", id) }
func errNoPin(id, name string) error { return fmt.Errorf("node %s has no pin %q", id, name) }
