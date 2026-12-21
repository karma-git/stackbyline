---
title: "When Karpenter consolidates nodes"
tags: [kubernetes, karpenter]
related:
  - repository: company/infrastructure
    path: kubernetes/karpenter/nodepool.yaml
    symbol: consolidateAfter
---

## Timing

Our NodePool uses `consolidateAfter: 10m`. Review the [timing](#timing) with the team before changing it.
