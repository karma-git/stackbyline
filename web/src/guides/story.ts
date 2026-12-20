// The two original narrations follow these paragraphs in order.
export const story = {
  en: {
    title: "Why I’m building Stackbyline",
    back: "Back to the demo",
    intro:
      "I’m building Stackbyline, an AI-native blogging platform for engineers. I want a simple way to write down what I learned the hard way and find it again six months later.",
    story:
      "Imagine you’re on call. A deployment fails. The runbook says to wait ten minutes before trying again. Why ten? Did anyone try five? The engineer who figured it out probably explained it in a chat thread you’ll never find.",
    search: "The question I’d ask ChatGPT",
    question:
      "“Why do we wait ten minutes before retrying a failed deployment? Find the post where we wrote about it and show me what happened when we tried five.”",
    answer:
      "That’s what AI-native means to me. I want to ask a question in ChatGPT, follow the link to the original post, and ask the author a follow-up in the comments. Stackbyline has a REST API, an MCP interface, and a CLI so you can work with your blog from the tools you already use.",
    writing: "From my notes to a post in two languages",
    markdown:
      "I can start a post as a Markdown file on my laptop and publish it straight from the terminal. If I’d rather finish it in the browser, I can open the same file on the site and see a live preview as I type.",
    translation:
      "When I’m working through a tricky idea, it’s easier to write in my native Russian. Right on the site, I can have AI translate the post into English, review it alongside the original, and publish both versions. I can also add audio for people who’d rather listen on their way to work.",
    choices: "Why build my own?",
    reason:
      "I looked at Forem, WriteFreely, and Zenn. Then I figured I could build a working version of what I wanted in one evening with an AI coding agent. That was a good enough reason to give it a shot.",
    closing:
      "The next time someone asks why we wait ten minutes, I’d like to send them a link.",
    try: "Explore a sample article",
  },
  ru: {
    title: "Зачем я делаю Stackbyline",
    back: "Вернуться в демо",
    intro:
      "Я делаю Stackbyline — AI-native платформу для блогов, в первую очередь для инженеров. Хочу, чтобы было легко написать о том, в чём с трудом разобрался, и так же легко найти эту статью через полгода.",
    story:
      "Представьте, что вы на дежурстве. Деплой не прошёл. В инструкции написано, что перед следующей попыткой нужно подождать десять минут. Почему десять? Кто-нибудь пробовал пять? Инженер, который в этом разобрался, наверняка всё объяснил в какой-нибудь ветке чата. Попробуй теперь её найди.",
    search: "Что я бы спросил у ChatGPT",
    question:
      "«Почему после неудачного деплоя мы ждём десять минут перед повторной попыткой? Найди статью, где мы об этом писали, и покажи, что произошло, когда попробовали подождать пять».",
    answer:
      "Вот что для меня значит AI-native. Хочу задать вопрос в ChatGPT, по ссылке перейти к исходной статье и уточнить детали у автора в комментариях. У Stackbyline есть REST API, MCP и CLI, чтобы с блогом можно было работать из привычных инструментов.",
    writing: "От заметок до статьи на двух языках",
    markdown:
      "Я могу написать статью в Markdown на ноутбуке и опубликовать её прямо из терминала. Если захочется дописать в браузере, я открою тот же файл на сайте. Рядом с текстом сразу видно, как будет выглядеть статья.",
    translation:
      "Сначала я пишу по-русски. На родном языке мне проще разобраться со сложной мыслью. Прямо на сайте я могу попросить ИИ перевести статью на английский, сверить перевод с оригиналом и опубликовать обе версии. А для тех, кому удобнее слушать по дороге на работу, можно добавить озвучку.",
    choices: "Почему я решил сделать свой блог",
    reason:
      "Я присматривался к Forem, WriteFreely и Zenn. А потом прикинул, что задумка достаточно простая и первую версию я могу написать с ИИ-агентом за вечер. Вот на это я и решил потратить вечер.",
    closing:
      "Когда в следующий раз кто-нибудь спросит, почему мы ждём десять минут, я хочу просто отправить ссылку.",
    try: "Открыть пример статьи",
  },
};
