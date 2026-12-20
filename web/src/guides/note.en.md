---
title: "When to release empty Karpenter nodes"
description: "A test plan for reducing the delay from ten minutes to five in one service pool."
tags: [kubernetes, karpenter]
related:
  - repository: company/infrastructure
    path: kubernetes/karpenter/nodepool.yaml
    symbol: consolidateAfter
---
In this pool, Karpenter waits ten minutes before starting consolidation on an empty node.

```yaml
disruption:
  consolidationPolicy: WhenEmpty
  consolidateAfter: 10m
```

## What to measure on one service

- How often does demand return between minutes five and ten?
- How long does it take to get from a pending pod to the first successful request?
- What happens to the cost per completed job?

## When to roll back

Write down the condition that would make your team restore the previous delay.
