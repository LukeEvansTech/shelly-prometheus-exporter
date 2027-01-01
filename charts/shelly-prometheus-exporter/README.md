# shelly-prometheus-exporter

![Version: 0.2.20](https://img.shields.io/badge/Version-0.2.20-informational?style=flat-square) ![Type: application](https://img.shields.io/badge/Type-application-informational?style=flat-square) ![AppVersion: 0.5.0](https://img.shields.io/badge/AppVersion-0.5.0-informational?style=flat-square)

A Helm chart for Kubernetes

## Steps to Use a Helm Chart

### 1. Add a Helm Repository

Helm repositories contain collections of charts. You can add an existing repository using the following command:

```bash
helm repo add shelly-prometheus-exporter https://lukeevanstech.github.io/shelly-prometheus-exporter
```

### 2. Install the Helm Chart

To install a chart, use the following command:

```bash
helm install my-shelly-prometheus-exporter shelly-prometheus-exporter/shelly-prometheus-exporter
```

### 3. View the Installation

You can check the status of the release using:

```bash
helm status my-shelly-prometheus-exporter
```

## Customizing the Chart

Helm charts come with default values, but you can customize them by using the --set flag or by providing a custom values.yaml file.

### 1. Using --set to Override Values

```bash
helm install my-shelly-prometheus-exporter shelly-prometheus-exporter/shelly-prometheus-exporter --set key1=value1,key2=value2
```

### 2. Using a values.yaml File

You can create a custom values.yaml file and pass it to the install command:

```bash
helm install my-shelly-prometheus-exporter shelly-prometheus-exporter/shelly-prometheus-exporter -f values.yaml
```

## Credentials from an Existing Secret

The chart can take the username and password of the devices from a Secret that you create in the namespace of the release. This is the recommended way.

Use a protected file outside the project containing only the password bytes, with no trailing newline. Set `PASSWORD_FILE` to its path.

```bash
kubectl create secret generic shelly-credentials --from-file=password="${PASSWORD_FILE:?set the path to the protected file}"
```

```yaml
image:
  tag: "0.5.0"
existingSecret: shelly-credentials
shellyexporter:
  secretDevices:
    - host: "<device-host>"
```

When upgrading from 0.2.16, copy only your chosen devices to `shellyexporter.secretDevices`. Set a nonblank `host` for every entry. With `existingSecret`, this list is required and replaces `shellyexporter.devices`, including when Helm restores earlier defaults with `--reuse-values`. Clear any old device list to avoid carrying it into a later change of mode.

Without `existingSecret`, use `shellyexporter.devices` and leave `shellyexporter.secretDevices` empty. Fresh installs start with no targets.

- Both shared and per-device credentials require exporter 0.4.0 or later. The default is 0.5.0. Use a semantic version for `image.tag` and an image with its own entrypoint.
- The username is optional. Without a `username` key in the Secret, the exporter uses `admin`.
- If your Secret has other key names, set `existingSecretKeys.username` and `existingSecretKeys.password`.
- A nonempty `username` or `password` under `shellyexporter.secretDevices` overrides that field for the selected device.
- The exporter reads the Secret when it starts. After you change the Secret, restart the Deployment.

## Memory

The container gets a memory request of `64Mi` and a memory limit of `128Mi` when `resources` sets no memory. This is sized for about 200 devices.

- To choose your own size, set `resources.requests.memory`, `resources.limits.memory` or both. The chart then adds no memory value of its own.
- CPU values under `resources` do not switch the default off.
- For no default, set `defaultMemory.request` and `defaultMemory.limit` to `""`.

## Upgrading to chart 0.2.18

Rotate any device password previously supplied through Helm values. Update other clients, restart the Deployment after migration and check collection. Previous values may remain in Helm release history.

For shared credentials, move the chosen devices to `shellyexporter.secretDevices` and remove redundant inline fields. To switch back to per-device credentials, clear `existingSecret`, set `shellyexporter.secretDevices: []`, and supply the full list under `shellyexporter.devices`.

With any inline credentials, the complete configuration is mounted from a managed Secret named after the release resource with a `-config` suffix. Choose a different name for `existingSecret`. Hosts alone use a ConfigMap. Both mount read-only at `/configs/k8s-config.yaml`.

The configuration checksum covers public settings only. With inline credentials, each Helm upgrade rolls the pods using the release revision. If your renderer keeps the revision constant, restart the Deployment after changing those values.

## Values

| Key                              | Type   | Default                                                                                                                                                                                          | Description                                                                                                                                                                                         |
| -------------------------------- | ------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| affinity                         | object | `{}`                                                                                                                                                                                             |                                                                                                                                                                                                     |
| defaultMemory.limit              | string | `"128Mi"`                                                                                                                                                                                        | Memory limit when `resources` sets no memory. Empty for none.                                                                                                                                       |
| defaultMemory.request            | string | `"64Mi"`                                                                                                                                                                                         | Memory request when `resources` sets no memory. Empty for none.                                                                                                                                     |
| existingSecret                   | string | `""`                                                                                                                                                                                             | Name of an existing Secret with the username and password for the Shelly devices. Needs exporter 0.4.0 or later (see `image.tag`).                                                                  |
| existingSecretKeys.password      | string | `"password"`                                                                                                                                                                                     | Key in the Secret that holds the password. The key must exist.                                                                                                                                      |
| existingSecretKeys.username      | string | `"username"`                                                                                                                                                                                     | Key in the Secret that holds the username. The key can be missing: the exporter then uses `admin`.                                                                                                  |
| fullnameOverride                 | string | `""`                                                                                                                                                                                             |                                                                                                                                                                                                     |
| image.pullPolicy                 | string | `"IfNotPresent"`                                                                                                                                                                                 |                                                                                                                                                                                                     |
| image.repository                 | string | `"ghcr.io/lukeevanstech/shelly-prometheus-exporter"`                                                                                                                                             |                                                                                                                                                                                                     |
| image.tag                        | string | `""`                                                                                                                                                                                             |                                                                                                                                                                                                     |
| imagePullSecrets                 | list   | `[]`                                                                                                                                                                                             | This is for the secretes for pulling an image from a private repository more information can be found here: <https://kubernetes.io/docs/tasks/configure-pod-container/pull-image-private-registry/> |
| livenessProbe.httpGet.path       | string | `"/health"`                                                                                                                                                                                      |                                                                                                                                                                                                     |
| livenessProbe.httpGet.port       | string | `"http"`                                                                                                                                                                                         |                                                                                                                                                                                                     |
| nameOverride                     | string | `""`                                                                                                                                                                                             | This is to override the chart name.                                                                                                                                                                 |
| nodeSelector                     | object | `{}`                                                                                                                                                                                             |                                                                                                                                                                                                     |
| podAnnotations                   | object | `{}`                                                                                                                                                                                             |                                                                                                                                                                                                     |
| podLabels                        | object | `{}`                                                                                                                                                                                             |                                                                                                                                                                                                     |
| podSecurityContext               | object | `{}`                                                                                                                                                                                             |                                                                                                                                                                                                     |
| readinessProbe.httpGet.path      | string | `"/health"`                                                                                                                                                                                      |                                                                                                                                                                                                     |
| readinessProbe.httpGet.port      | string | `"http"`                                                                                                                                                                                         |                                                                                                                                                                                                     |
| replicaCount                     | int    | `1`                                                                                                                                                                                              |                                                                                                                                                                                                     |
| resources                        | object | `{}`                                                                                                                                                                                             | Container resources, used as given. Without a memory request or limit here, `defaultMemory` is added.                                                                                               |
| securityContext                  | object | `{}`                                                                                                                                                                                             |                                                                                                                                                                                                     |
| service.name                     | string | `"http"`                                                                                                                                                                                         |                                                                                                                                                                                                     |
| service.port                     | int    | `8080`                                                                                                                                                                                           |                                                                                                                                                                                                     |
| service.type                     | string | `"ClusterIP"`                                                                                                                                                                                    |                                                                                                                                                                                                     |
| serviceAccount.annotations       | object | `{}`                                                                                                                                                                                             | Annotations to add to the service account                                                                                                                                                           |
| serviceAccount.automount         | bool   | `true`                                                                                                                                                                                           | Automatically mount a ServiceAccount's API credentials?                                                                                                                                             |
| serviceAccount.create            | bool   | `true`                                                                                                                                                                                           | Specifies whether a service account should be created                                                                                                                                               |
| serviceAccount.name              | string | `""`                                                                                                                                                                                             | The name of the service account to use. If not set and create is true, a name is generated using the fullname template                                                                              |
| serviceMonitor                   | object | `{"enabled":false,"interval":"30s","labels":{},"metricRelabelings":[],"namespace":"","path":"/metrics","relabelings":[],"scheme":"http","scrapeTimeout":"30s","targetLabels":[],"tlsConfig":{}}` | Configuration for the Prometheus ServiceMonitor                                                                                                                                                     |
| serviceMonitor.enabled           | bool   | `false`                                                                                                                                                                                          | Enable or disable the creation of a ServiceMonitor resource                                                                                                                                         |
| serviceMonitor.interval          | string | `"30s"`                                                                                                                                                                                          | Interval at which metrics should be scraped                                                                                                                                                         |
| serviceMonitor.labels            | object | `{}`                                                                                                                                                                                             | Labels to add to the ServiceMonitor resource                                                                                                                                                        |
| serviceMonitor.metricRelabelings | list   | `[]`                                                                                                                                                                                             | Relabeling rules for the metrics before ingestion                                                                                                                                                   |
| serviceMonitor.namespace         | string | `""`                                                                                                                                                                                             | Namespace where the ServiceMonitor resource should be created. Defaults to Release.Namespace                                                                                                        |
| serviceMonitor.path              | string | `"/metrics"`                                                                                                                                                                                     | Path to scrape for metrics                                                                                                                                                                          |
| serviceMonitor.relabelings       | list   | `[]`                                                                                                                                                                                             | Relabeling rules for the scraped metrics                                                                                                                                                            |
| serviceMonitor.scheme            | string | `"http"`                                                                                                                                                                                         | Scheme to use for scraping metrics (http or https)                                                                                                                                                  |
| serviceMonitor.scrapeTimeout     | string | `"30s"`                                                                                                                                                                                          | Timeout for scraping metrics                                                                                                                                                                        |
| serviceMonitor.targetLabels      | list   | `[]`                                                                                                                                                                                             | Target labels to add to the scraped metrics                                                                                                                                                         |
| serviceMonitor.tlsConfig         | object | `{}`                                                                                                                                                                                             | TLS configuration for scraping metrics                                                                                                                                                              |
| shellyexporter.debug             | bool   | `false`                                                                                                                                                                                          | Enable or disable debug mode for the Shelly Exporter.                                                                                                                                               |
| shellyexporter.devices           | list   | `[]`                                                                                                                                                                                             | Devices to monitor when existingSecret is unset.                                                                                                                                                    |
| shellyexporter.secretDevices     | list   | `[]`                                                                                                                                                                                             | Only these devices use existingSecret. Required when existingSecret is set.                                                                                                                         |
| shellyexporter.updateInterval    | int    | `30`                                                                                                                                                                                             | Interval (in seconds) at which the exporter updates device data.                                                                                                                                    |
| tolerations                      | list   | `[]`                                                                                                                                                                                             |                                                                                                                                                                                                     |
| volumeMounts                     | list   | `[]`                                                                                                                                                                                             | Additional volumeMounts on the output Deployment definition.                                                                                                                                        |
| volumes                          | list   | `[]`                                                                                                                                                                                             | Additional volumes on the output Deployment definition.                                                                                                                                             |

---

Autogenerated from chart metadata using [helm-docs v1.14.2](https://github.com/norwoodj/helm-docs/releases/v1.14.2)
