---
title: "Как пользоваться Stackbyline в браузере, VS Code и Zed"
description: "Зачем держать пустой узел ещё десять минут? Начнём с одной строки в конфигурации Karpenter, опубликуем заметку и найдём статью из редактора по имени параметра."
tags: [stackbyline, markdown, vscode, zed]
---
## Опубликуйте заметку в демо

Посмотрите на [пример с Karpenter](#/article/running-karpenter-in-production). Под текстом есть блок **Related code**. Он связывает статью с ключом `consolidateAfter` в файле `nodepool.yaml`. Нажмите **Markdown**, чтобы увидеть эту связь в начале файла. Запись оригинала можно послушать в плеере под тегами.

1. Скачайте короткий пример выше. В демо выберите **Account → Maya Chen**, если сейчас вы вошли как читатель.
2. Откройте [редактор](#/write), нажмите **Import** и выберите скачанный файл. Проверьте заголовок, теги и **Related code**. Добавьте, как вы поймёте, что узел освободили слишком рано.
3. Нажмите **Publish**. Теперь найдите в ленте заголовок заметки. Переключитесь через **Account** на **Sam Taylor**, откройте статью и оставьте вопрос в **Discussion**.

На этом сайте изменения видны только в текущей вкладке. Сохраните свою работу через **Markdown**, прежде чем нажать **Account → Reset demo**. Сброс удалит правки и комментарии в демо.

## Создайте свою заметку из кода

Для этого шага достаточно исходников [Stackbyline](https://github.com/karma-git/stackbyline), Go 1.26.12 или новее и Make. Из корня репозитория в Bash или Zsh выполните команды ниже. Выберите свободные имена файлов для заметки и предпросмотра.

```sh
make cli
export PATH="$PWD/bin:$PATH"
export COMMUNITY_REPOSITORY=company/infrastructure
printf '%s\n' 'consolidateAfter: 10m' |
  community note --language yaml \
    --path kubernetes/karpenter/nodepool.yaml > note.md
community check note.md
community preview note.md > preview.html
```

Откройте `preview.html` в браузере. В `note.md` уже есть фрагмент YAML и связь с кодом. Замените вопросы в шаблоне своими наблюдениями и проверьте, что в тексте нет секретов. Эти команды работают локально без токена.

## Найдите статью на своём сервере

У публичного демо нет API. Для поиска из IDE запустите `make demo` с Docker Compose, откройте `http://localhost:3000` и войдите как Maya Chen. На свежей базе у примера Karpenter уже есть нужная связь. В **Account → API tokens** выпустите токен **Read** для поиска или **Draft**, если хотите ещё и отправить черновик.

В том же терминале введите токен по запросу. Не сохраняйте его в файлах проекта.

```sh
export COMMUNITY_URL=http://localhost:3000
printf 'Stackbyline token '
read -rs COMMUNITY_TOKEN
printf '\n'
export COMMUNITY_TOKEN
community find --path kubernetes/karpenter/nodepool.yaml \
  --symbol consolidateAfter
```

В результате должна появиться **Running Karpenter in production**. Если список пуст, повторите поиск без `--symbol` и сверьте имя репозитория и путь с блоком `related`. Для существующей базы можно импортировать и опубликовать [исходный пример](https://github.com/karma-git/stackbyline/blob/main/internal/app/examples/1.md).

## Повторите поиск из IDE

Откройте каталог `editors/example` как корень проекта. Редактору нужны `community` в `PATH` и `COMMUNITY_REPOSITORY=company/infrastructure`. В файле `kubernetes/karpenter/nodepool.yaml` выделите только `consolidateAfter`.

- **VS Code.** С Node.js 24 выполните `make vsix` из корня Stackbyline. Установите `bin/stackbyline.vsix` через **Extensions: Install from VSIX…**. Сохраните адрес и токен командой **Stackbyline: Set Server and Token…**. В контекстном меню выделения выберите **Stackbyline → Find Articles for Selected Symbol**.
- **Zed.** Через **zed: install dev extension** укажите `editors/zed` для шаблонов `sb-note` и `sb-related`. Для команд откройте **zed: open tasks** и добавьте семь записей из [tasks.json](https://github.com/karma-git/stackbyline/blob/main/editors/zed/tasks.json) в глобальные задачи. Запустите Zed с переменными из терминала. Для открытия локальной заметки добавьте команду `zed` в `PATH`. В **task: spawn** выберите **Stackbyline: Find Articles for Selected Symbol**.

Выделите всю строку и выберите **Create Local Note from Selection**, чтобы начать свою статью. С токеном Draft команда **Create Private Draft…** после подтверждения создаёт новый личный черновик. Для ревью в Git сохраните Markdown в подключённом каталоге и откройте PR или MR.

По окончании теста отзовите токен в **Account → API tokens**. Выполните `unset COMMUNITY_TOKEN` и остановите локальное демо командой `docker compose --env-file demo.env down`.

[Подробная настройка IDE](https://github.com/karma-git/stackbyline/blob/main/docs/ide.md) · [Подключение Git](https://github.com/karma-git/stackbyline/blob/main/docs/git-publishing.md) · [Как устроена публикация](#/about/architecture/ru)
