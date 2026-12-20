---
title: "Когда освобождать пустые узлы Karpenter"
description: "План проверки для сервисного пула перед изменением интервала с десяти минут до пяти."
tags: [kubernetes, karpenter]
related:
  - repository: company/infrastructure
    path: kubernetes/karpenter/nodepool.yaml
    symbol: consolidateAfter
---
Сейчас Karpenter ждёт десять минут, прежде чем начать консолидацию пустого узла в этом пуле.

```yaml
disruption:
  consolidationPolicy: WhenEmpty
  consolidateAfter: 10m
```

## Что проверим на одном сервисе

- Как часто нагрузка возвращается между пятой и десятой минутами?
- Сколько времени проходит от появления ожидающего пода до первого успешного запроса?
- Как меняется стоимость выполнения одной задачи?

## Когда откатим изменение

Запишите здесь условие, при котором команда вернёт прежний интервал.
