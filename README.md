# Гостевая книга (Serverless / Yandex Cloud)

Простое веб-приложение «Гостевая книга» без аутентификации, написанное на Go и развёрнутое на serverless-сервисах Yandex Cloud.

**Ссылка на приложение:** https://d5d0h43rq0e55p0ujn4t.pzzsjmlr.apigw.yandexcloud.net/

## Архитектура и используемые сервисы

- **Фронтенд:** статическая HTML/JS-страница, отдаётся через **Serverless Functions** (`golang123`). В интерфейсе отображаются версия фронта, версия бэкенда и имя текущей реплики.
- **Бэкенд:** HTTP-сервер на Go (`net/http`), запущен в двух репликах (`replica-1` и `replica-2`) в **Serverless Containers**. Образы хранятся в **Container Registry**.
- **Маршрутизация и балансировка:** **API Gateway** объединяет фронт (`/`) и API (`/api/messages`) на одном HTTPS-домене, скрывает контейнеры бэкенда от прямого доступа и распределяет запросы между репликами в соотношении 50/50 (canary release).
- **База данных:** **Serverless YDB** (таблица `messages`).

## Структура репозитория

```text
.
├── backend/
│   ├── main.go              # HTTP-сервер, работа с YDB, режим --init-db
│   ├── go.mod
│   ├── go.sum
│   └── Dockerfile           # Сборка образа для Serverless Containers
├── frontend/
│   ├── index.html           # UI гостевой книги
│   ├── handler.go           # Обработчик Cloud Functions (отдаёт index.html)
│   └── go.mod
├── infra/
│   └── apigw.yaml           # OpenAPI-спецификация API Gateway
├── scripts/
│   ├── init-db.sh           # Создание схемы таблицы в YDB (--init-db)
│   ├── deploy-backend.sh    # Сборка образа, push в Registry и деплой 2 реплик
│   └── deploy-frontend.sh   # Упаковка и деплой новой версии функции фронта
├── .env.example             # Пример переменных окружения с ID ресурсов
├── .gitignore
└── README.md
```

## Скрипты автоматизации

Перед запуском убедитесь, что настроены `yc` CLI и Docker (`yc container registry configure-docker`), а также скопируйте `.env.example` в `.env` и проверьте значения переменных:

```bash
cp .env.example .env
```

- **Инициализация схемы в YDB** (запускает бэкенд с флагом `--init-db` без старта HTTP-сервера):
  ```bash
  ./scripts/init-db.sh
  ```

- **Сборка и обновление реплик бэкенда** (первым аргументом передаётся версия):
  ```bash
  ./scripts/deploy-backend.sh 1.0.0
  ```

- **Обновление функции фронтенда** (первым аргументом передаётся версия):
  ```bash
  ./scripts/deploy-frontend.sh 1.0.0
  ```
