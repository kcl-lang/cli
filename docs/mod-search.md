# Search Modules

`kcl mod search` searches the KCL modules published on [Artifact Hub](https://artifacthub.io/packages/search?kind=20), so you can find a module without leaving the terminal:

```shell
$ kcl mod search cert-manager --limit 2
NAME                          VERSION  DESCRIPTION                                                  URL
cert-manager                  0.3.0    `cert-manager` module contains definitions for cert-manager  https://artifacthub.io/packages/kcl/kcl-module/cert-manager
cert-manager-limit-dns-names  0.1.0    `cert-manager-limit-dns-names` is a KCL validation module    https://artifacthub.io/packages/kcl/kcl-module/cert-manager-limit-dns-names
2 of 4 modules are shown, use '--limit' to show more
```

## Keywords

The most relevant modules come first. Deprecated modules are left out.

| Command | Modules |
| --- | --- |
| `kcl mod search network policy` | Match both `network` and `policy` |
| `kcl mod search network or policy` | Match `network` or `policy` |
| `kcl mod search "k8s -config"` | Match `k8s` but not `config` |
| `kcl mod search '"network policy"'` | Match the phrase `network policy` |
| `kcl mod search` | All the modules |

At most 20 modules are shown. When more modules match, `kcl mod search` says so on the error output, and `--limit` shows more of them:

```shell
kcl mod search --limit 100
```

## Add a module

The modules of [kcl-lang/modules](https://github.com/kcl-lang/modules), whose URL starts with `https://artifacthub.io/packages/kcl/kcl-module/`, are in the default registry. Add the latest version of one to the current module by its name:

```shell
kcl mod add cert-manager
```

The modules of other publishers are in other registries or Git repositories. Open the URL of the module for how to install it, e.g. with `kcl mod add oci://<registry>/<repository> --tag <tag>`.

`VERSION` is the latest version on Artifact Hub, where a version always has three numbers. The tag in the registry can be shorter: version `1.36.0` of `k8s` has the tag `1.36`, so `kcl mod add k8s:1.36` adds it and `kcl mod add k8s:1.36.0` does not find it.

## Use the results in a script

`--output json` writes the modules as a JSON array, with the whole description and the repository that the module is published from:

```shell
$ kcl mod search kind-kcl --output json
[
  {
    "name": "kind-kcl",
    "version": "0.0.1",
    "description": "`kind-kcl` is working for generate the kind configuration with KCL.",
    "url": "https://artifacthub.io/packages/kcl/kind-kcl/kind-kcl",
    "repository": "https://github.com/liangyuanpeng/kind-kcl"
  }
]
```

## Search another Artifact Hub instance

`--endpoint` searches another instance, e.g. one that an organization hosts for its own modules:

```shell
kcl mod search k8s --endpoint https://hub.example.com
```

The search uses the proxy set by `KPM_PROXY`, or by `HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY`, the same as `kcl mod add`.
