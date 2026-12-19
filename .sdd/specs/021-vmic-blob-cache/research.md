# Cache reconciliation notes

- The earlier OVF lookup returned an empty envelope for other library types. The resulting YAML `null` could have an up-to-date version. A cache hit therefore requires both the ConfigMap value and matching format-specific status.
- A download session can report the content version. The file and storage listing APIs take an item ID, so the provider checks the version after each listing before using it. The checks detect observed changes without providing a transaction across vCenter and Kubernetes.
- The metadata reader can see a new ConfigMap before it sees the new VMIC status. Both versions must match the image before reporting its hardware version.
- The controller integration tests share a manager. A retry from an earlier item could consume the next test’s fake. Each test now publishes its own clients for a single ID and deletes its cache before teardown.
