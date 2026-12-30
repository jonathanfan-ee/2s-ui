# Source IP traffic in the admin panel

Open **Clients** and select the IP badge beside a client. The existing live list
shows current connections. The history below it groups uploads and downloads by
ingress panel and source IP, including closed TCP and UDP connections. Select
the current month, previous month or one calendar day. Units are decimal.

## Opt in

On the master and each participating ingress panel, enable traffic retention
and set the service environment variable `SUI_SOURCE_IP_TRAFFIC=1` before
starting the panel. Leave this unset on panels where address history is not
needed. Use a consistent timezone. The history uses the master calendar and
UTC hour buckets. In timezones with fractional-hour offsets, boundary hours
are assigned by their start time.

The feature cannot reconstruct older sessions. It keeps at most 31 days
of queryable history, subject to the shorter panel retention setting. Cleanup
runs daily. The application excludes the address table from database exports.
Full filesystem copies can still include it. Restrict access to administrators,
API tokens and storage backups. No subscriber endpoint exposes this history.

## Interpretation

- A row records the source seen by the inbound, with no source port,
  destination or content. IPv4-mapped addresses become IPv4. IPv6 addresses
  are kept intact. Loopback, unspecified and unauthenticated traffic is skipped.
  NAT and relays can put many people behind one address.
- The panel queries enabled nodes assigned to this client, even if the client
  is offline. A failed node, disabled recorder on a queried node, truncated
  time window or more than 500 rows per panel yields a partial report.
  Unassigned nodes are not queried.
- Use these counters for diagnosis only. They never affect limits. Avoid
  adding records across multiple hops of the same transfer. Ingress and exit
  counters may differ. Samples arrive on the normal statistics flush interval.
  Abrupt termination or a full diagnostic buffer can lose unflushed data.
