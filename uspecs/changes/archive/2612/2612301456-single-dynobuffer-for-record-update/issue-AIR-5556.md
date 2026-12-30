# voedger,  istructsmem: use one dynobuffer instead of three for record updates

- URL: https://untill.atlassian.net/browse/AIR-5556
- ID: AIR-5556
- State: in-progress
- Author: Denis Gribanov
- Labels: none
- Assignees: Denis Gribanov
- Linked issues: [AIR-1640](https://untill.atlassian.net/browse/AIR-1640) (parent)

## Why

When an event updates a record, `updateRecType` keeps three records, and each record has its own dynobuffer:

- `originRec`: the record as it is in storage
- `changes`: the fields that the CUD sets
- `result`: the original record with the changes applied

All three buffers stay in memory as long as the event does, and the PLog cache keeps events. To build `result`, the code copies every field of the original one by one. So the cost of an update depends on how many fields the record has, not on how many fields changed. For example, updating a record with 110 fields takes 385 allocations.

There is also a second problem. The code uses `originRec.empty()` to check whether the original is loaded. A record with no user fields is also "empty". So for such a record, `Apply` reads the original from storage again and builds the update again.

## What

- Use one dynobuffer for each updated record: the buffer in `changes`.
- Keep the original and the result as encoded user-field bytes, which `ToBytes()` produces.
- Build the result in four steps:

  1. Load the original bytes into the buffer with `Reset`.
  2. Set the changed fields and clear the emptied fields.
  3. Call `ToBytes()` to get the result.
  4. Load the changes back with `Reset`, so the event still shows only the changes.
- Write the result bytes directly to storage, without a separate result record.
- `Apply` never changes the buffer of an event that is already built. Async actualizers can read the same event from the PLog cache at the same time.
- Replace the `empty()` check with a flag that says the original is loaded.
- The `Apply2` callback now gets records loaded from the bytes being stored, for both creates and updates.
- Nothing changes in the data: PLog and WLog event bytes, record bytes and CUD views stay byte-for-byte the same.

## Results 

[http://162.55.84.112:3000/d/c0e987ba-1575-4908-8ece-7887d26c3181/performance?orgId=1&from=1798466744974&to=1798499957624](http://162.55.84.112:3000/d/c0e987ba-1575-4908-8ece-7887d26c3181/performance?orgId=1&from=1798466744974&to=1798499957624)

| Metric                             | Optimized | Normal daily | Change                                   |
| ---------------------------------- | --------- | ------------ | ---------------------------------------- |
| Commands/s                         | 3,628.0   | 3,464.0      | 🟢 +4.74%                                 |
| Avg CP latency                     | 45.86 ms  | 47.88 ms     | 🟢 −4.22%                                 |
| Avg CP exec time                   | 39.50 µs  | 49.23 µs     | 🟢 −19.77%                                |
| Projector time per command         | 26.86 ms  | 28.19 ms     | 🟢 −4.74%                                 |
| App node CPU time per command      | 3.210 ms  | 3.387 ms     | 🟢 −5.21%                                 |
| App node CPU busy                  | 98.01%    | 98.53%       | Same (CPU-bound)                         |
| Storage PUT latency                | 7.75 ms   | 8.12 ms      | 🟢 −4.52%                                 |
| Storage PUTBATCH latency           | 8.34 ms   | 8.71 ms      | 🟢 −4.20%                                 |
| Scylla write latency (coordinator) | 3.85 ms   | 3.80 ms      | +1.3%, about the same                    |
| DB nodes CPU                       | 29.8%     | 28.2%        | +5.6% (more load from higher throughput) |
| App node memory used               | 15.85 GiB | 15.90 GiB    | About −50 MB, too small to matter        |
| Lowest 1-min commands/s            | 3,406     | 3,257        | 🟢 +4.6%                                  |
| CP errors                          | 0         | 0            | Same                                     |
