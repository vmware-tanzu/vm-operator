# Cache reconciliation notes

- The OVF lookup yields an empty envelope for other library types, so a YAML `null` can carry an up-to-date version. A cache hit therefore requires both the ConfigMap value and matching format-specific status.
- A download session can report the content version. The file and storage listing APIs take an item ID, so the provider checks the version after each listing before using it. The checks detect observed changes without providing a transaction across vCenter and Kubernetes.
- The metadata reader can see a new ConfigMap before it sees the new VMIC status. Both versions must match the image before reporting its hardware version.
