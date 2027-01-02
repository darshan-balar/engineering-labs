// Command worker runs one case, as many times as asked, and prints the results
// as a JSON list. The runner in
// the parent folder starts it in a container with network delay.
package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"
	"sync"

	"github.com/darshan-balar/engineering-labs/conn-reuse-lab/probe"
)

func main() {
	log.SetFlags(0)
	body := flag.String("body", "100 B", "body to send")
	client := flag.String("client", "close only", "what the client does with it")
	n := flag.Int("n", 100, "requests")
	runs := flag.Int("runs", 1, "times to run it, all at once, each with its own server and client")
	flag.Parse()

	b, err := probe.FindBody(*body)
	if err != nil {
		log.Fatal(err)
	}
	c, err := probe.FindClient(*client)
	if err != nil {
		log.Fatal(err)
	}
	results := make([]probe.Result, *runs)
	var wg sync.WaitGroup
	for i := range results {
		wg.Go(func() {
			r, err := probe.Run(b, c, *n)
			if err != nil {
				log.Fatal(err)
			}
			results[i] = r
		})
	}
	wg.Wait()
	if err := json.NewEncoder(os.Stdout).Encode(results); err != nil {
		log.Fatal(err)
	}
}
