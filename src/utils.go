package main

import (
	"bufio"
	"os"
)

func fileToLines(fileName string) (lines []string, err error) {
	file, err := os.Open(fileName)
	if err != nil {
		return lines, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	return lines, scanner.Err()
}
