# orbital

a tiny local deploy system

## Install

```sh
curl -LsSf https://raw.githubusercontent.com/rkvmar/orbital/main/install-remote.sh | sh
```

## Usage

```sh
orbital launch <git-url> [name]
orbital update <name>
orbital config <name>
orbital env <name>
orbital stop <name>
orbital start <name>
orbital run <name>
orbital status
orbital log <name>
orbital remove <name>
orbital db add <type> [flags]
orbital bucket add <name> [--port <port>]
orbital proxy start               start the HTTPS reverse proxy for configured domains
orbital stop proxy                stop the proxy
```
