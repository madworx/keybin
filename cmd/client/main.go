package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/madworx/keybin/internal/client"
)

func main() {
	urlPtr := flag.String("url", "", "URL to fetch GPG key and PUT encrypted file")
	filenamePtr := flag.String("filename", "", "Filename to encrypt")
	flag.Parse()

	if *urlPtr == "" || *filenamePtr == "" {
		fmt.Println("Usage: program -url <URL> -filename <filename>")
		os.Exit(1)
	}

	if _, err := os.Stat(*filenamePtr); os.IsNotExist(err) {
		fmt.Println("File does not exist")
		os.Exit(1)
	}

	keyBytes, _, err := client.DownloadPublicKey(*urlPtr + "/key") // TODO fix
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}

	if err := client.EncryptAndUpload(*urlPtr, *filenamePtr, keyBytes); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}

	fmt.Println("File encrypted and uploaded successfully.")
}
