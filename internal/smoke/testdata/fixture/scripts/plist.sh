# shellcheck shell=sh
#
# The fixture's scripts source this.

# plist writes the property list at $1 from the key and string pairs after
# it.
plist() {
	file=$1
	shift
	plutil -create xml1 "$file"
	while [ $# -gt 0 ]; do
		plutil -insert "$1" -string "$2" "$file"
		shift 2
	done
}

# part builds the executable of one part of an app at $1.
part() {
	go build -trimpath -o "$1" ./cmd/smokepart
}
