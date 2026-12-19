export const articles = {
  "stackbyline-ru": [
    [
      "p",
      "Я делаю Stackbyline — AI-native платформу для блогов, в первую очередь для инженеров. Хочу, чтобы было легко написать о том, в чём с трудом разобрался, и так же легко найти эту статью через полгода."
    ],
    [
      "p",
      "Представьте, что вы на дежурстве. Деплой не прошёл. В инструкции написано, что перед следующей попыткой нужно подождать десять минут. Почему десять? Кто-нибудь пробовал пять? Инженер, который в этом разобрался, наверняка всё объяснил в какой-нибудь ветке чата. Попробуй теперь её найди."
    ],
    [
      "h",
      "Что я бы спросил у ChatGPT"
    ],
    [
      "quote",
      "«Почему после неудачного деплоя мы ждём десять минут перед повторной попыткой? Найди статью, где мы об этом писали, и покажи, что произошло, когда попробовали подождать пять»."
    ],
    [
      "p",
      "Вот что для меня значит AI-native. Хочу задать вопрос в ChatGPT, по ссылке перейти к исходной статье и уточнить детали у автора в комментариях. У Stackbyline есть REST API, MCP и CLI, чтобы с блогом можно было работать из привычных инструментов."
    ],
    [
      "h",
      "От заметок до статьи на двух языках"
    ],
    [
      "p",
      "Я могу написать статью в Markdown на ноутбуке и опубликовать её прямо из терминала. Если захочется дописать в браузере, я открою тот же файл на сайте. Рядом с текстом сразу видно, как будет выглядеть статья."
    ],
    [
      "p",
      "Сначала я пишу по-русски. На родном языке мне проще разобраться со сложной мыслью. Прямо на сайте я могу попросить ИИ перевести статью на английский, сверить перевод с оригиналом и опубликовать обе версии. А для тех, кому удобнее слушать по дороге на работу, можно добавить озвучку."
    ],
    [
      "h",
      "Почему я решил сделать свой блог"
    ],
    [
      "p",
      "Я присматривался к Forem, WriteFreely и Zenn. А потом прикинул, что задумка достаточно простая и первую версию я могу написать с ИИ-агентом за вечер. Вот на это я и решил потратить вечер."
    ],
    [
      "p",
      "Когда в следующий раз кто-нибудь спросит, почему мы ждём десять минут, я хочу просто отправить ссылку."
    ]
  ],
  "stackbyline-en": [
    [
      "p",
      "I’m building Stackbyline, an AI-native blogging platform for engineers. I want a simple way to write down what I learned the hard way and find it again six months later."
    ],
    [
      "p",
      "Imagine you’re on call. A deployment fails. The runbook says to wait ten minutes before trying again. Why ten? Did anyone try five? The engineer who figured it out probably explained it in a chat thread you’ll never find."
    ],
    [
      "h",
      "The question I’d ask ChatGPT"
    ],
    [
      "quote",
      "“Why do we wait ten minutes before retrying a failed deployment? Find the post where we wrote about it and show me what happened when we tried five.”"
    ],
    [
      "p",
      "That’s what AI-native means to me. I want to ask a question in ChatGPT, follow the link to the original post, and ask the author a follow-up in the comments. Stackbyline has a REST API, an MCP interface, and a CLI so you can work with your blog from the tools you already use."
    ],
    [
      "h",
      "From my notes to a post in two languages"
    ],
    [
      "p",
      "I can start a post as a Markdown file on my laptop and publish it straight from the terminal. If I’d rather finish it in the browser, I can open the same file on the site and see a live preview as I type."
    ],
    [
      "p",
      "When I’m working through a tricky idea, it’s easier to write in my native Russian. Right on the site, I can have AI translate the post into English, review it alongside the original, and publish both versions. I can also add audio for people who’d rather listen on their way to work."
    ],
    [
      "h",
      "Why build my own?"
    ],
    [
      "p",
      "I looked at Forem, WriteFreely, and Zenn. Then I figured I could build a working version of what I wanted in one evening with an AI coding agent. That was a good enough reason to give it a shot."
    ],
    [
      "p",
      "The next time someone asks why we wait ten minutes, I’d like to send them a link."
    ]
  ],
  "karpenter": [
    [
      "p",
      "The cheapest node is expensive if it disappears halfway through a job. Our first autoscaling experiment packed the cluster tightly, then spent the morning moving the same pods between nodes."
    ],
    [
      "h",
      "Start with the workload"
    ],
    [
      "p",
      "Separate interruptible builds from long-running services. Give the build pool a short consolidation delay and start the service pool with empty nodes only. This fragment belongs under a Karpenter v1 NodePool spec."
    ],
    [
      "code",
      "disruption:\n  consolidationPolicy: WhenEmpty\n  consolidateAfter: 10m\n  budgets:\n    - nodes: \"10%\""
    ],
    [
      "p",
      "A disruption budget limits voluntary disruption. It cannot keep a spot instance alive. Make sure a lost node does not take every replica with it."
    ],
    [
      "h",
      "Measure the gap"
    ],
    [
      "p",
      "Record three timestamps for every scale-out event."
    ],
    [
      "table",
      "| Signal | What it tells you |\n| --- | --- |\n| Pod pending | Demand exceeds available capacity |\n| Node ready | The provider and bootstrap delay |\n| First successful request | The actual user-visible wait |"
    ],
    [
      "p",
      "Compare the last interval with the time your queue can absorb a burst. If the queue fills first, keep a small buffer of low-priority pods with realistic resource requests. A pending workload can preempt them while new capacity starts."
    ],
    [
      "h",
      "Roll out slowly"
    ],
    [
      "p",
      "Try a single namespace, then a single service tier. Compare cost per completed job alongside scheduling latency and interrupted builds. A smaller bill means very little if engineers have to rerun their builds."
    ]
  ],
  "postgresql-indexes": [
    [
      "p",
      "A feed has a deceptively simple query. Fetch the newest twenty published articles for one author. A table full of drafts changes the cost of doing this well."
    ],
    [
      "h",
      "Look at the plan"
    ],
    [
      "code",
      "EXPLAIN (ANALYZE, BUFFERS)\nSELECT title, published_at\nFROM articles\nWHERE status = 'published' AND author_id = 42\nORDER BY published_at DESC, id DESC\nLIMIT 20;"
    ],
    [
      "p",
      "Watch for a sort before the limit and check how many rows the filter removes. Repeat with an author who posts every day and one who posts twice a year."
    ],
    [
      "h",
      "Match the access pattern"
    ],
    [
      "code",
      "CREATE INDEX CONCURRENTLY author_timeline\nON articles (author_id, published_at DESC, id DESC)\nWHERE status = 'published';"
    ],
    [
      "p",
      "Equality on the leading column leaves the remaining keys in feed order. The partial predicate keeps drafts out. The final ID gives entries with the same timestamp a stable order."
    ],
    [
      "h",
      "Verify the trade-off"
    ],
    [
      "p",
      "Measure write latency and index size as well as read latency. Run the same plan after the index has been used for a week. Distribution and visibility change as the table ages."
    ]
  ],
  "react-state": [
    [
      "p",
      "A teammate pasted a link to a filtered view. I saw the entire catalog. We had put the filter in component state and forgotten that sharing the result was part of the feature."
    ],
    [
      "h",
      "Decide who owns each value"
    ],
    [
      "p",
      "Keep an unfinished search input local. Commit the query to the URL when the form is submitted. Fetch the results using the URL as the key."
    ],
    [
      "code",
      "function searchPath(term: string) {\n  const params = new URLSearchParams(location.search)\n  params.set(\"q\", term.trim())\n  params.delete(\"page\")\n  return \"/catalog?\" + params.toString()\n}"
    ],
    [
      "h",
      "Test the history"
    ],
    [
      "p",
      "Open two filters in succession. Go back, reload, and copy the address into a new tab. Each view should show the same results for the same address. Check the empty query too. That is where a stale default tends to sneak in."
    ]
  ],
  "go-tracing": [
    [
      "p",
      "Tracing works best when the same context travels from the handler to every downstream operation. A fresh background context breaks both cancellation and the trace."
    ],
    [
      "h",
      "Pass the caller's context"
    ],
    [
      "code",
      "ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)\ndefer cancel()\nrows, err := pool.Query(ctx, query, userID)"
    ],
    [
      "h",
      "Read the gaps"
    ],
    [
      "p",
      "Look at wall-clock time on the critical path. Parallel spans can sum to more than the total duration. A gap before a database span may indicate time waiting for a connection. Measure pool acquisition separately before optimizing the SQL."
    ]
  ],
  "platform-runbook": [
    [
      "p",
      "Write for the engineer who just woke up. Start with the symptom and a link to the relevant dashboard. Include a way to confirm that the alert is still active."
    ],
    [
      "h",
      "Make the first action reversible"
    ],
    [
      "p",
      "Describe a safe observation, the expected result, and the next branch. Put recovery instructions alongside each change. Include the service owner and escalation path."
    ],
    [
      "h",
      "Rehearse the handoff"
    ],
    [
      "p",
      "Ask someone outside the team to work through the runbook against staging. Every question they ask is a candidate for the next edit."
    ]
  ],
  "go-connection-pool": [
    [
      "p",
      "Reserve connections for maintenance and migrations before you split the remainder between workloads. Count the maximum number of replicas during a rolling update."
    ],
    [
      "h",
      "A concrete budget"
    ],
    [
      "p",
      "With 100 connections, 20 reserved and ten simultaneous replicas, each replica gets at most eight. If each starts two independent pools, divide that budget again."
    ],
    [
      "h",
      "Watch the wait time"
    ],
    [
      "p",
      "Track acquisition latency, timeouts, and idle connections. High acquisition latency with low database CPU can point to transactions held open across a network call."
    ]
  ]
};
