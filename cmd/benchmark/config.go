package main

import (
	"flag"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Config holds the configuration parameters for the benchmarking tool.
type Config struct {
	HostID      string
	URL         string
	Iterations  int
	Profiles    []string
	Clients     []int
	Percentiles []int
}

// validateURL checks if the given string is a valid URL.
func validateURL(u string) bool {
	_, err := url.ParseRequestURI(u)
	return err == nil
}

// splitCSVtoInts splits a comma-separated string into a slice of ints, validating each one.
func splitCSVtoInts(csv string, name string) ([]int, error) {
	if csv == "" {
		return nil, nil // Return nil slice if input is empty
	}
	strs := strings.Split(csv, ",")
	ints := make([]int, len(strs))
	for i, s := range strs {
		var err error
		ints[i], err = strconv.Atoi(s)
		if err != nil || ints[i] < 1 {
			return nil, fmt.Errorf("%s contains invalid value: %s", name, s)
		}
	}
	return ints, nil
}

// parseArgs parses the command line arguments and returns a Config struct.
func parseArgs() (*Config, error) {
	var cfg Config

	flag.StringVar(&cfg.HostID, "host_id", "", "Host ID (defaults to OS hostname)")
	flag.StringVar(&cfg.URL, "url", "", "URL of the server to be benchmarked")
	flag.IntVar(&cfg.Iterations, "iterations", 20_000, "Number of iterations (default 1,000,000)")
	profiles := flag.String("profiles", "std", "Comma separated list of profiles (defaults to 'std')")
	clients := flag.String("clients", "1,4,8,16", "Comma separated list of integers (defaults to 1,10,100)")
	percentiles := flag.String("percentiles", "50,90,95,99", "Comma separated list of integers (defaults to 50,90,95)")

	flag.Parse()

	if cfg.HostID == "" {
		hostID, err := os.Hostname()
		if err != nil {
			return nil, fmt.Errorf("error getting hostname: %v", err)
		}
		cfg.HostID = hostID
	}

	if cfg.URL == "" || !validateURL(cfg.URL) {
		return nil, fmt.Errorf("you must provide a valid URL")
	}

	cfg.Profiles = strings.Split(*profiles, ",")

	var err error
	cfg.Clients, err = splitCSVtoInts(*clients, "clients")
	if err != nil {
		return nil, err
	}

	cfg.Percentiles, err = splitCSVtoInts(*percentiles, "percentiles")
	if err != nil {
		return nil, err
	}

	return &cfg, nil
}
