//go:build !notifyapp

package main

// notifyApp is none in a build without the notifyapp tag, which needs no
// zip in the tree.
var notifyApp []byte
