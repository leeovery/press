package fakemac

// Seal signs path with sig as Sign does, but whatever code is nested in it:
// a bundle a codesign that let unsigned code through signed.
var Seal = seal
