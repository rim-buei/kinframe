# Contributing to kinframe

Bug reports, translation fixes and pull requests are welcome.

## Reproduce an issue

Describe the browser, device, steps, expected result and what happened.
For upload or playback issues, include the file format and approximate size.
Use disposable media. Remove personal photos, email addresses, signed URLs,
invitation links, account IDs and credentials from screenshots and logs.

## Test a change

Use Go 1.27 or later. Run the checks that cover your change from the repository root.

```sh
go test -race ./...
for file in internal/library/*.js; do node --check "$file" || exit 1; done
node --test scripts/test_zip.mjs
```

Install FFmpeg for video tests. The [local integration tests](docs/serverless.md#local-checks)
use a simulated AWS environment. See [Terraform checks](docs/terraform.md#local-checks)
for infrastructure changes.

For UI work, check English and Japanese on narrow and wide screens.
Include screenshots taken with sample data. In your pull request, explain
the user-visible change, checks run and any deployment or migration steps.

[Architecture](docs/serverless.md) · [Reporting a security issue](SECURITY.md)
