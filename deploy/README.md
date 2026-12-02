# Выкат Timecode на демосервер

Выкат обновляет существующий Docker-сервис Timecode на Linux amd64. Он использует сеть `timecode-demo`, контейнер PostgreSQL `timecode-demo-db` и текущий прокси, который обращается к `app:8080`. Настройки приложения и исходный MP4 уже находятся в `/opt/timecode-demo/app.env` и `/opt/timecode-demo/atlanty.mp4`.

## Подготовка сервера

Установи скрипт и Dockerfile из проверенного коммита. Скрипту нужны Bash, Docker, curl и flock.

```sh
sudo install -o root -g root -m 0755 deploy/release.sh /usr/local/sbin/timecode-release
sudo install -o root -g root -m 0644 deploy/Dockerfile /opt/timecode-demo/Dockerfile
```

Создай SSH-пользователя `timecode-deploy` с отдельным ключом и доступом только к команде выката. Добавь его открытый ключ в `authorized_keys` с ограничениями:

```text
restrict,command="/usr/bin/sudo -n /usr/local/sbin/timecode-release" ssh-ed25519 ПУБЛИЧНЫЙ_КЛЮЧ
```

Через `visudo` выдай право на эту команду без аргументов:

```text
timecode-deploy ALL=(root) NOPASSWD: /usr/local/sbin/timecode-release ""
```

Каталог `/opt/timecode-demo` и файлы настроек принадлежат администратору сервера. Скрипт создаёт отдельный каталог `/opt/timecode-demo/videos` для записи пользователем контейнера. Он монтируется постоянно и сохраняет загруженные MP4 при замене контейнера.

## Настройки GitHub

В **Settings → Environments** создай окружение `demo` и разреши выкат из ветки `main`.

| Тип | Имя | Значение |
| --- | --- | --- |
| Variable | `TIMECODE_DEPLOY_HOST` | DNS-имя или IPv4 SSH-сервера |
| Variable | `TIMECODE_DEMO_URL` | Публичный HTTPS-адрес демо без завершающего слеша |
| Secret | `TIMECODE_DEPLOY_KEY` | Закрытый ключ пользователя `timecode-deploy` |
| Secret | `TIMECODE_DEPLOY_HOST_KEY` | Строка `known_hosts` с ключом сервера, сверенным у провайдера или через консоль сервера |

После первого успешного прогона CI в настройках защиты `main` добавь обязательную проверку **Go checks**. Существующее требование одного одобрения остаётся в этом правиле. В **Settings → General** можно разрешить auto-merge для PR.

Первый выкат запусти через **Actions → Deploy demo → Run workflow** из `main`. После проверки демо создай переменную репозитория `TIMECODE_AUTO_DEPLOY=true` в **Settings → Secrets and variables → Actions → Variables**, чтобы выкатывать обновления после слияния.

## Проверка и восстановление

Скрипт перед переключением проверяет `/health` и `/videos` в отдельном контейнере. Workflow повторяет проверку по публичному адресу после переключения. При изменении SQL-миграций скрипт сохраняет копию PostgreSQL в `/opt/timecode-demo/backups` перед запуском новой версии. Миграции должны сохранять совместимость с ещё работающей версией приложения.

Если переключение не прошло, скрипт автоматически возвращает прежний контейнер при совпадении набора миграций. При изменении набора миграций скрипт оставляет прежний контейнер и резервную копию для ручного восстановления.
