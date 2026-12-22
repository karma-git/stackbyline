// Isolated Chat Completions fixture. Only the test title needs a unique response.
import { createServer } from "node:http";
createServer(async (req, res) => {
  if (req.url !== "/v1/chat/completions" || req.method !== "POST") {
    res.writeHead(404).end();
    return;
  }
  let raw = "";
  for await (const chunk of req) raw += chunk;
  const { messages } = JSON.parse(raw);
  const input = JSON.parse(messages[1].content);
  const reverse = messages[0].content.includes(
    "English technical prose into Russian",
  );
  const segments = input.segments.map((text) =>
    reverse
      ? text.includes("TestEN")
        ? "Перевод" + text.split("TestEN").at(-1)
        : "Переведённый текст"
      : text.includes("TestRU")
        ? "TestEnglish" + text.split("TestRU").at(-1)
        : "Translated passage",
  );
  res.writeHead(200, { "Content-Type": "application/json" });
  res.end(
    JSON.stringify({
      id: "chatcmpl-synthetic",
      object: "chat.completion",
      created: 1770000000,
      model: "synthetic",
      choices: [
        {
          index: 0,
          message: { role: "assistant", content: JSON.stringify({ segments }) },
          finish_reason: "stop",
        },
      ],
      usage: { completion_tokens: 12, prompt_tokens: 15, total_tokens: 27 },
    }),
  );
}).listen(35493, "127.0.0.1");
