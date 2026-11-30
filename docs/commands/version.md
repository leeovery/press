# `press version`: which press is on this Mac

Run it to see which press your release tool's hooks will find on your `PATH`.

## Example

```bash
# Print the version of press on PATH
press version
```

```text
press version 0.2.0
```

`press --version` prints the same line.

## Synopsis

```text
Usage: press version
```

`press version` takes no arguments and no flags.

## Details

`press version` reads no config file, needs no project, and writes no log. It runs anywhere, even on
a Mac with no `account.toml` yet. A press built from a checkout without a version stamped in prints
`press version dev`.

The kept release records the press that built it in a file named `built-by`, in the same words.

It exits 0, or 2 if you give it an argument.

## Related

- [`press check`](check.md) checks this Mac can sign and notarise.
- [All commands](../commands.md)
