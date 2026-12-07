# Registry Credential Providers

By default, `kcl registry login` logs in to an OCI registry with a username and a password or an identity token. This is the `basic` credential provider. With `--provider`, the credential comes from a credential provider instead, so no static credential has to be created, stored or distributed.

| Provider | Credential | Registries |
| --- | --- | --- |
| `basic` (default) | `--username` with `--password`, `--password-stdin` or a prompt | Any OCI registry |
| `gcp` | An access token of the service account of the GCE instance or the GKE pod (Workload Identity), from the GCE metadata server | Google Artifact Registry and Container Registry |

`--username`, `--password` and `--password-stdin` cannot be used with a provider other than `basic`.

## GCP Workload Identity

### Prerequisites

- `kcl` runs in a GKE pod with Workload Identity, or on a GCE instance with a service account. On GCE, the access scopes of the instance must allow access to the registry.
- The Google service account can read the repository (`roles/artifactregistry.reader`), or also write it (`roles/artifactregistry.writer`) to push packages.

### Set up Workload Identity on GKE

1. Create a Google service account and let it read the repositories of the project:

   ```shell
   PROJECT=$(gcloud config get-value project)
   gcloud iam service-accounts create kcl-puller --display-name="kcl puller"
   gcloud projects add-iam-policy-binding "$PROJECT" \
       --member="serviceAccount:kcl-puller@$PROJECT.iam.gserviceaccount.com" \
       --role="roles/artifactregistry.reader"
   ```

2. Let the Kubernetes service account `my-ksa` in the namespace `my-namespace` act as the Google service account:

   ```shell
   gcloud iam service-accounts add-iam-policy-binding \
       "kcl-puller@$PROJECT.iam.gserviceaccount.com" \
       --role="roles/iam.workloadIdentityUser" \
       --member="serviceAccount:$PROJECT.svc.id.goog[my-namespace/my-ksa]"
   kubectl annotate serviceaccount my-ksa -n my-namespace \
       iam.gke.io/gcp-service-account="kcl-puller@$PROJECT.iam.gserviceaccount.com"
   ```

3. Run `kcl` in a pod that uses `my-ksa`.

### Log in and use the registry

```shell
kcl registry login us-docker.pkg.dev --provider gcp
kcl run oci://us-docker.pkg.dev/<project>/<repository>/<package> --tag <version>
```

The registry is the host only, e.g. `us-docker.pkg.dev` or `gcr.io`, without a scheme or a repository path.

### How it works

`kcl registry login --provider gcp`:

1. checks that it runs on GCE or GKE, and gets an access token of the service account from the metadata server;
2. logs in to the registry with the token (with the username `oauth2accesstoken`) and stores it in the credentials file `config.json`, the same as a login with a password;
3. records that the registry uses the `gcp` provider in `providers.json`, next to `config.json` in the `.kpm/config` directory of the package home (`$KCL_PKG_PATH`).

An access token expires after about an hour. The commands that download or push packages, such as `kcl run`, `kcl mod add`, `kcl mod pull` and `kcl mod push`, find the provider of the registry in `providers.json`, and get a new token from the metadata server when they connect to the registry. So they keep working after the token of the login has expired.

A later `kcl registry login` with a username and a password removes the record, and the commands use that username and password again. `kcl registry logout` removes both the stored credential and the record.

### Troubleshooting

| Error | Cause |
| --- | --- |
| `failed to get the credential of '<registry>' from the 'gcp' credential provider: kpm auth: not running on GCE/GKE: ...` | `kcl` does not run on GCE or GKE, or it cannot reach the metadata server. |
| `failed to login '<registry>', please check registry, username and password is valid` | The service account has no access to the registry. |
| `invalid reference: invalid registry "<registry>"` | The registry was given with a scheme or a repository path. Pass the host only. |
