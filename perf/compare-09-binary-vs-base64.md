# Phase 9 — ws-binary vs base64 comparison (XPORT-03)

Compared 2026-07-05T22:42:05Z on AMD Ryzen 9 7950X3D 16-Core Processor (32 CPU). ws-binary (SPEC §11 Option B) vs the FROZEN Phase-8 base64 baseline `perf/baseline-08-base64.json` (captured 2026-07-05T21:18:27Z), same hermetic workload. 3 runs/mode, 8s window.

## Per-frame wire bytes

| metric | ws-binary | base64 (frozen) | base64 (live) |
|---|---|---|---|
| wire bytes/frame | 16562 | 22146 | 22093 |
| raw JPEG bytes/frame | 16471 | 16536 | 16496 |

- **Wire reduction vs frozen base64: 25.2%** (binary ≈ base64 × 0.748).
- **base64 overhead removed vs frozen: 33.7%** (base64 is that much larger than the binary wire — base64's 4:3 expansion).
- base64 expands 3 payload bytes to 4 wire chars (~+33% over the payload). Option B sends the raw JPEG as a MessageBinary body + a tiny frame_meta, so the wire drops to ~0.75x the base64 wire (≈25% fewer bytes), i.e. the ~33% base64 overhead (overhead measured as a fraction of the binary/payload wire) is removed.

## Server CPU (per frame)

| metric | ws-binary | base64 (frozen) | base64 (live) |
|---|---|---|---|
| JSON-marshal p50 (ms) | 0.00357 | 0.02437 | 0.02376 |
| send p50 (ms) | 0.05627 | 0.04093 | 0.04888 |

- Binary marshals only a tiny `frame_meta` (no base64-encode-into-JSON), so server marshal CPU drops from 0.02437 ms → 0.00357 ms/frame.

## Client decode CPU (finding F8: floor-robust)

- **ws-binary floor-robust aggregate: 2.1202 ms/frame** (total createImageBitmap decode 682.7 ms over 322 frames).
- Per-frame proxies (FLOOR-LIMITED at ~0.1ms, not primary): ws-binary 2.5000 ms, base64 frozen 0.4667 ms, base64 live 0.5333 ms.
- F8: per-frame decode (rendered-arrival) sits at the ~0.1ms performance.now() floor, so binaryFloorRobustAggMs (total createImageBitmap decode wall-time / frame count over the run) is the primary, floor-robust client-decode number. createImageBitmap decodes OFF the main thread, so this is decode latency, not blocking main-thread CPU.

## Capability handshake proof

- **auto:** client selected `ws-binary`, decoded 107 binary frames.
- **ws-base64 forced (fallback):** client requested `ws-binary` but server ignored it → 0 binary frames, base64 delivered 13.1 fps.
- auto: the browser sends select_transport ws-binary on caps and decodes binary frames (autoClientSelectedTransport=ws-binary, autoBinaryFramesDecoded>0). ws-base64 forced: the client still REQUESTS ws-binary (base64ForcedClientSelectedTransport=ws-binary) but the server IGNORES it (operator override), so 0 binary frames are decoded and base64 still renders (base64ForcedDeliveredFps>0) — the Option-A fallback is intact.

## Assertions (over REAL numbers)

- byteReductionOK: **true**
- serverMarshalDropOK: **true**
- negotiationOK: **true**

byteReduction: base64 overhead vs frozen = 33.7% (want ~33%, gate 28-40%) and wire reduction = 25.2% (want ~25%, gate >=20%); serverMarshal: binary 0.0036ms < base64Frozen 0.0244ms = true; negotiation: auto selected "ws-binary" + 107 binary frames decoded; base64-forced delivered 13.1 fps.
