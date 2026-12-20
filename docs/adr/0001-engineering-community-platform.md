# ADR-0001 — Engineering Community Platform

- Дата: 2026-12-16
- Статус: Proposed (предложение на обсуждение)
- Цель: оригинальная бесплатная open-source self-hosted платформа технических публикаций и обмена знаниями.
- Первый сценарий: инженерное сообщество внутри компании. Затем отдельный публичный экземпляр.

## Контекст и решение

Мы создаём сообщество вокруг статей, а не корпоративную wiki, Q&A или универсальную CMS. Авторы пишут Markdown в браузере либо IDE, коллеги читают, обсуждают и находят авторов и специалистов по темам. Приоритеты: простота, низкая стоимость, корпоративный SSO, переносимость контента, качественный оригинальный интерфейс.

Написать самостоятельный модульный монолит на Go. Не форкать Forem, Apache Answer или WriteFreely целиком. Использовать библиотеки и архитектурные паттерны с проверкой лицензий. Одна production СУБД (PostgreSQL), один основной процесс, один способ запуска. Никаких обязательных внешних Git-репозиториев, Node-сервера, платных API, AI-агентов, очередей, Redis, векторных БД и Kubernetes.

## Исследование и альтернативы

Проверены выбранные файлы исходников и официальная документация 16.12.2026. Ссылки на основные ветки изменяемы. Это целевой обзор кода, не полная проверка безопасности, лицензий и производительности.

| Проект | Источники | Вывод |
| --- | --- | --- |
| Apache Answer | [README](https://github.com/apache/answer/blob/main/README.md), [question entity](https://github.com/apache/answer/blob/dc6589fbe1517b69c7624faa92dfa13555aaee41/internal/entity/question_entity.go), [answer entity](https://github.com/apache/answer/blob/dc6589fbe1517b69c7624faa92dfa13555aaee41/internal/entity/answer_entity.go), [vote repo](https://github.com/apache/answer/blob/dc6589fbe1517b69c7624faa92dfa13555aaee41/internal/repo/activity/vote_repo.go), [rank service](https://github.com/apache/answer/blob/dc6589fbe1517b69c7624faa92dfa13555aaee41/internal/service/rank/rank_service.go), [frontend](https://github.com/apache/answer/blob/main/ui/package.json), [установка](https://answer.apache.org/docs/installation/) | Apache-2.0; Go/React/Vite/CodeMirror. Голоса и изменение репутации в транзакции, ограничения на получение очков. OAuth2 через плагины, S3 опционально. Модель Q&A с принятыми ответами и закрытием вопросов слишком тесно связана с бизнес-логикой. Брать паттерны, не форк. |
| WriteFreely | [README](https://github.com/writefreely/writefreely/blob/develop/README.md), [posts](https://github.com/writefreely/writefreely/blob/develop/posts.go), [collections](https://github.com/writefreely/writefreely/blob/develop/collections.go), [OAuth](https://github.com/writefreely/writefreely/blob/develop/oauth.go), [go.mod](https://github.com/writefreely/writefreely/blob/develop/go.mod) | AGPL-3.0; Go, шаблоны, SQLite/MySQL; публичные/приватные публикации, OAuth, ActivityPub. Отличный референс минимальной эксплуатации; социальную часть и UI пришлось бы существенно расширять. |
| Forem | [README](https://github.com/forem/forem/blob/main/README.md), [Article](https://github.com/forem/forem/blob/main/app/models/article.rb), [Reaction](https://github.com/forem/forem/blob/main/app/models/reaction.rb), [Follow](https://github.com/forem/forem/blob/main/app/models/follow.rb), [deployment](https://github.com/forem/forem/blob/main/config/deploy.yml) | AGPL-3.0; Rails/Preact, PostgreSQL+pgvector, Redis, web/job, Sidekiq. AI API опционален, pgvector требуется для текущих миграций. Лучший продуктовый референс социальной модели, но слишком много зависимостей для нашего MVP. |
| Memos | [README](https://github.com/usememos/memos/blob/main/README.md), [архитектура](https://github.com/usememos/memos/blob/7bf733d6c22ea567ab28b5c3223888a45e196b72/AGENTS.md), [frontend](https://github.com/usememos/memos/blob/main/web/package.json), [license](https://github.com/usememos/memos/blob/main/LICENSE) | MIT; Go раздаёт Vite/React SPA, встроенную в бинарник; несколько драйверов БД. Архитектурный референс, не полноценное сообщество длинных статей. Не копировать multi-DB и RPC-codegen на старте. |
| Zenn editor | [код](https://github.com/zenn-dev/zenn-editor), [CLI workflow](https://zenn.dev/zenn/articles/zenn-cli-guide) | MIT: Markdown frontmatter, локальное превью, CLI. JS-конвертер HTML рассчитан на Node; взять workflow, не зависимость от Node в production. |
| Qiita / Qiita Team | [Qiita](https://qiita.com/), [компания](https://corp.qiita.com/company/) | Подписки на авторов и теги, рейтинги, отдельный корпоративный продукт. Референс обнаружения экспертов. |
| Hashnode | [продукт](https://hashnode.com/) | Rich/Markdown-режимы, экспорт статей, UX публикации. Полностью self-hosted backend не подтверждён. |
| daily.dev | [repo](https://github.com/dailydotdev/daily), [apps](https://github.com/dailydotdev/apps), [Squads](https://github.com/dailydotdev/daily/discussions/2128) | Лента, закладки, тематические группы. Код frontend открыт; готовность полного backend к самостоятельному запуску не проверена. |
| Material for MkDocs | [документация](https://squidfunk.github.io/mkdocs-material/) | Референс форматирования кода, оглавлений, callouts, не социальный backend. |

Ниша — гипотеза, не доказательство отсутствия конкурентов. Корпоративные wiki и базы знаний конкурируют за внимание, но имеют другой основной сценарий.

## Предлагаемая архитектура

- HTTP: Go net/http + chi (или стандартный mux), JSON REST, OpenAPI; frontend и API на одном origin.
- Data: PostgreSQL + pgx/sqlc, версионированные SQL migrations (кандидат goose). Markdown — источник истины, очищенный HTML — пересоздаваемое представление. Ревизии в БД. Обязательной связи с Git нет.
- UI: React, TypeScript, Vite, Tailwind и доступные UI-компоненты. Встроить собранные assets в Go через go:embed, Node только для разработки и сборки. Первая версия — корпоративная SPA, перед публичным релизом — Go-rendered HTML страниц статей с canonical/OG метаданными (проверить SEO и подход к progressive enhancement отдельно).
- Markdown: CodeMirror 6, Goldmark GFM, ограничительная HTML-санитизация на сервере. Запрет произвольного HTML, скриптов и embeds. Debounced authenticated preview использует тот же renderer, что публикация. Подсветка, оглавление, ссылки, fenced blocks, таблицы; Mermaid strict/sandbox или статический рендер, математические формулы после базового тестирования.
- Auth: настраиваемый OIDC authorization-code + PKCE, state и nonce, проверка issuer/audience/expiry через проверенную библиотеку. Идентификатор пользователя — issuer+subject, не email. Allowlist корпоративного IdP/тенанта, маппинг групп на роли опционально. Сессии в БД, Secure HttpOnly SameSite cookies, CSRF, отзыв сессий; роли admin/author/member. Публичная регистрация выключена по умолчанию.
- Search: PostgreSQL FTS + GIN, веса title/tags/body. Начать с simple-конфигурации для разноязычных технических терминов; затем оценить словари EN/RU и pg_trgm. Проверка видимости во всех поисковых запросах. [Документация GIN](https://www.postgresql.org/docs/18/textsearch-indexes.html).
- Media: local volume с авторизованным чтением приватных вложений, ограничениями размера и валидацией форматов. S3-совместимый backend — позже, до многорепличного деплоя.
- Cache: immutable frontend assets с hash; ETag/Cache-Control/CDN для публичных статей. Приватный контент не проходит через публичный кеш; private/no-store в зависимости от чувствительности. Redis только при измеренной необходимости.
- Config: env/flags, secrets из платформы. Один экземпляр = одно сообщество. Корпоративный и публичный экземпляры с отдельными БД, хранилищами, секретами и IdP.

### Логическая модель данных

users, identities (unique issuer+subject), sessions, articles (draft/published/archived, author, slug, body_md, body_html, published_at, version), article_revisions, tags, article_tags, comments, article_votes, author_follows, tag_follows, assets, moderation_actions, skill_endorsements (позже), reputation_events (позже). FK, уникальные constraints и индексы cursor pagination. Авторизация и видимость проверяются на сервере.

Репутация — сигнал вклада в сообщество, а не оценка сотрудника или формальная квалификация. Начать с позитивных «полезно», прозрачной отмены голоса (unique article+voter, запрет самоголосования). Корпоративный рейтинг opt-in/отключаемый. Затем журнал событий репутации, транзакционное изменение итогов, лимиты и аудит. Роли не зависят от кармы.

Подтверждения навыков отличаются от сигналов по публикациям: unique endorser+recipient+skill, запрет self-endorsement, отзыв, ссылки на подтверждающие статьи. Не присваивать профессиональную квалификацию автоматически и не использовать историю для скрытого HR scoring.

## Roadmap

1. Foundations: monorepo, сборка/встраивание UI, Postgres migrations, OIDC, роли, закрытый deployment, seed/demo, health endpoints.
2. Publishing: editor + preview, черновики, autosave с проверкой версии, publish/unpublish, Markdown import/export + опциональный frontmatter, медиа, статьи, теги, лента, поиск.
3. Corporate pilot: комментарии, «полезно», закладки, подписки на авторов/теги (если нужны пилоту), базовая модерация, аудит админов, backup/restore runbook, accessibility/security tests.
4. Community growth: профиль экспертизы, репутация на основании журнала, opt-in рейтинг, уведомления. Метрики участия без слежки за сотрудниками.
5. Public release: публичные провайдеры входа, signup controls, rate limits, антиспам, жалобы, SEO/OG/RSS, политика публичного кеша, правила модерации, export и документация.
6. IDE CLI: scoped personal access tokens, явные команды import/publish, optimistic version check; локальный preview с тем же Go renderer при возможности. Git sync — только опционально.
7. [Stackbyline Reader](../reader.md) для iOS и Android. Первый сценарий — скачать инженерную статью, слушать её в дороге и открыть пример кода без сети.

### Мобильное чтение · решение от 20.12.2026

Раньше мы исключали нативные приложения из плана. Фоновое прослушивание при заблокированном экране и доступ к коду в дороге оправдывают небольшой клиент на Expo, React Native и TypeScript. Один клиент подключается к выбранному сайту. Владелец сайта может по-прежнему публиковать только статические файлы. Центральная учётная запись, отдельный сервер для телефона и платные сервисы сборки не нужны.

- Статический сайт размещает `feed.json` с Markdown и необязательными ссылками на MP3. Встроенный пример использует те же статьи и готовые озвучки, что и публичное демо.
- Собственный экземпляр отдаёт через `GET /api/reader` список опубликованных статей, а через `GET /api/reader/{slug}` — одну статью. Для Git-источников используем уже подготовленный HTML из PostgreSQL согласно [ADR-0005](0005-git-publishing.md). Чтение не вызывает Git API и генераторы озвучки.
- Гостевое чтение разрешено только в публичном режиме. Для закрытого экземпляра пользователь вводит токен Read. Он хранится в защищённом хранилище ОС. Доступ к публикации и актуальность аудио сервер проверяет при каждой загрузке.
- Закладки, загруженные статьи, MP3 и позиция воспроизведения остаются на устройстве. Пользователь явно сохраняет офлайн-копии и может удалить их. Отзыв доступа останавливает новые запросы, но не удаляет уже скачанный материал с чужого телефона.
- В пилоте проверяем переход от текста к аудио, возврат к сохранённой позиции после перезапуска, работу без сети и смену источника. Редактор, комментарии, администрирование, push и синхронизацию между устройствами оставляем за рамками пилота.

Non-goals: платежи, ML-рекомендации, федерация, автоматический cross-posting из компании на публичный сайт, основной runtime storage в Git, микросервисы, CI для каждой статьи.

## Деплой, нагрузка и критерии качества

Docker Compose: app + PostgreSQL; TLS через имеющийся corporate ingress/reverse proxy либо Caddy; volumes или опциональное object storage. Helm chart после Docker-пилота. Цель для одного VPS — 2 vCPU/4 GB, ориентир публичного малонагруженного пилота €5–15/мес без оплаты труда, домена и HA; зависит от тарифов, доступности и backups. Не проверенная гарантия ресурсов/цены.

Первый benchmark: 10 тыс. статей, 1 тыс. пользователей, 100 одновременных читателей, 30-минутный read-heavy сценарий. Цель p95 article/feed API <300 мс и <1% 5xx на целевой нагрузке; фиксировать железо, состояние кеша, объём БД и планы запросов. Проверить конкурентное голосование, права черновиков/медиа, XSS/CSRF, upload abuse, revocation, migrations и восстановление backup. Не утверждать capacity до тестов.

Масштабирование: кеш публичных статей через CDN → оптимизация SQL/пулов → shared media storage и stateless replica за балансировщиком → отдельная БД при доказанном bottleneck. HA PostgreSQL только при требованиях доступности.

## Open source и корпоративное внедрение

Предложение: Apache-2.0 для оригинального кода (проверить требования компании и лицензии зависимостей). MIT-проекты Memos/Zenn и Apache Answer полезны как источники паттернов. Forem и WriteFreely (AGPL) — концептуальные референсы; не переносить их код в Apache-licensed продукт без проверки обязательств. Лицензия контента отдельно от лицензии ПО. Корпоративный контент остаётся закрытым; согласовать публичную публикацию кода и вкладов с работодателем, когда применимо. Никаких корпоративных секретов, скриншотов и proprietary content в публичном repo.

## Acceptance и открытые решения

- Сотрудник без GitHub может войти, опубликовать Markdown-статью, найти публикацию коллеги и обсудить её.
- App + Postgres запускаются по документированному compose; backup восстанавливается.
- Приватные API, медиа, поиск и лента не протекают через публичные маршруты/CDN.
- Markdown import/export без потерь в документированном формате; preview эквивалентен опубликованному HTML.
- Оригинальный responsive UI проходит дизайн и accessibility review.
- Уточнить корпоративный IdP, политики безопасности, разрешённый хостинг, владение контентом и допустимость рейтингов/endorsement. Утвердить лицензию, название и сроки отдельно.
- Исходники сторонних проектов изучались выборочно; локальные сборки, полноценные security review и нагрузочные тесты не проводились.
