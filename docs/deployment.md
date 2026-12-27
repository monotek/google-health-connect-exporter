# Deployment

Get a refresh token first: see [google-cloud-setup.md](google-cloud-setup.md).

## Docker

Each GitHub release publishes an image to `ghcr.io/monotek/google-health-connect-exporter` for
`linux/amd64` and `linux/arm64`, tagged `X.Y.Z`, `X.Y`, `X` and `latest`. Build locally with `make image`.

```sh
docker run -d --name google-health-exporter -p 127.0.0.1:8080:8080 \
  -e GOOGLE_CLIENT_ID -e GOOGLE_CLIENT_SECRET -e GOOGLE_REFRESH_TOKEN \
  -e TZ=Europe/Berlin \
  ghcr.io/monotek/google-health-connect-exporter:latest
```

The image runs as UID 65532 without a shell. Run `login` on your laptop rather than in the container:
the OAuth redirect goes to `127.0.0.1`, which the browser can't reach inside a container. On Linux
you can run it in the container with host networking and a writable volume:

```sh
mkdir -p data
docker run --rm -it --network host --user "$(id -u)" -v "$PWD/data:/data" \
  -e GOOGLE_CLIENT_ID -e GOOGLE_CLIENT_SECRET \
  ghcr.io/monotek/google-health-connect-exporter:latest login
```

## Kubernetes

### Helm

The [prometheus-google-health-exporter](https://github.com/prometheus-community/helm-charts/tree/main/charts/prometheus-google-health-exporter)
chart in the prometheus-community repository deploys the exporter. It is published as an OCI
artifact at `oci://ghcr.io/prometheus-community/charts/prometheus-google-health-exporter`. Put the
credentials in a secret of your own, so they stay out of your values:

```sh
kubectl create secret generic google-health-exporter \
  --from-literal=client-id="$GOOGLE_CLIENT_ID" \
  --from-literal=client-secret="$GOOGLE_CLIENT_SECRET" \
  --from-literal=refresh-token="$GOOGLE_REFRESH_TOKEN"
```

```yaml
# values.yaml
config:
  timezone: Europe/Berlin
  # dataTypes: [heart-rate, steps, sleep]
credentials:
  existingSecret: google-health-exporter
resources:
  requests: {cpu: 10m, memory: 32Mi}
  limits: {memory: 32Mi}
serviceMonitor:
  enabled: true
  # Must match your Prometheus' serviceMonitorSelector, e.g. the kube-prometheus-stack release name
  additionalLabels:
    release: kube-prometheus-stack
```

```sh
helm install google-health-exporter \
  oci://ghcr.io/prometheus-community/charts/prometheus-google-health-exporter -f values.yaml
```

The `config` values map to the environment variables in [configuration.md](configuration.md), and
`credentials.existingSecretKeys` changes the key names the chart reads from the secret. Instead of
`existingSecret` you can set `credentials.clientId`, `clientSecret` and `refreshToken`, and the chart
creates the secret. Enable `serviceMonitor` only with the Prometheus Operator installed, and set
`serviceMonitor.additionalLabels` to what its `serviceMonitorSelector` selects: kube-prometheus-stack
selects `release: <its release name>` by default and silently ignores a ServiceMonitor without it, so
the install succeeds but no metrics are scraped. The chart's
[values.yaml](https://github.com/prometheus-community/helm-charts/blob/main/charts/prometheus-google-health-exporter/values.yaml)
lists all options.

### Plain manifests

Without Helm, apply these manifests:

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: google-health-exporter
stringData:
  GOOGLE_CLIENT_ID: '1234-abc.apps.googleusercontent.com'
  GOOGLE_CLIENT_SECRET: 'GOCSPX-...'
  GOOGLE_REFRESH_TOKEN: '1//0g...'
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: google-health-exporter
spec:
  replicas: 1
  selector:
    matchLabels: {app: google-health-exporter}
  template:
    metadata:
      labels: {app: google-health-exporter}
    spec:
      containers:
        - name: exporter
          image: ghcr.io/monotek/google-health-connect-exporter:latest
          envFrom:
            - secretRef: {name: google-health-exporter}
          env:
            - {name: TZ, value: Europe/Berlin}
          ports:
            - {name: metrics, containerPort: 8080}
          livenessProbe:
            httpGet: {path: /healthz, port: metrics}
          resources:
            requests: {cpu: 10m, memory: 32Mi}
            limits: {memory: 32Mi}
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities: {drop: [ALL]}
---
apiVersion: v1
kind: Service
metadata:
  name: google-health-exporter
  labels: {app: google-health-exporter}
spec:
  selector: {app: google-health-exporter}
  ports:
    - {name: metrics, port: 8080}
```

Keep `replicas: 1`: every replica polls the API on its own. With the Prometheus Operator, add a
`ServiceMonitor` that selects `app: google-health-exporter` on port `metrics`
(see [configuration.md](configuration.md#prometheus)).

## Securing /metrics

`/metrics` has no authentication and serves your heart rate, HRV and step counts to anyone who can
reach the port. Limit who can connect:

- **Docker or a plain binary:** publish the port on loopback only (`-p 127.0.0.1:8080:8080`, as
  above) or set `LISTEN_ADDRESS=127.0.0.1:8080`. When Prometheus runs in a container on the same
  Docker network, it can scrape `google-health-exporter:8080` without a published port.
- **Kubernetes:** keep the Service `ClusterIP` (no `NodePort`, `LoadBalancer` or Ingress) and allow
  only Prometheus with a NetworkPolicy. Adjust the namespace and pod labels to your Prometheus:

```yaml
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: google-health-exporter
spec:
  podSelector:
    matchLabels: {app: google-health-exporter}
  policyTypes: [Ingress]
  ingress:
    - from:
        - namespaceSelector:
            matchLabels: {kubernetes.io/metadata.name: monitoring}
          podSelector:
            matchLabels: {app.kubernetes.io/name: prometheus}
      ports:
        - {port: metrics}
```

With the Helm chart, select the pods with `app.kubernetes.io/name: prometheus-google-health-exporter`
instead of `app: google-health-exporter`, and use the port name `http` instead of `metrics`.

A NetworkPolicy only takes effect when the cluster's network plugin enforces it (e.g. Calico or
Cilium). Kubelet liveness probes still reach `/healthz` with most plugins.
