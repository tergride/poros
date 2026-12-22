<div align="center">

<img src="src/assets/img/mark.png" width="96" alt="Логотип Poros">

# Project Poros

[Сайт](https://poros.tergride.dev/) · [Исходный код](https://github.com/tergride/poros) · [Поддержка](https://github.com/tergride/poros/issues) · [История изменений](CHANGELOG.md) · [Выпуски](https://github.com/tergride/poros/releases)

**Портативный клиент VPN и прокси для Windows**<br>
на [sing-box](https://github.com/SagerNet/sing-box) и [Xray-core](https://github.com/XTLS/Xray-core): простой режим на каждый день и расширенный со всеми настройками

[![Latest release](https://img.shields.io/github/v/release/tergride/poros?style=flat-square&label=release&color=1e6fe0)](https://github.com/tergride/poros/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/tergride/poros/total?style=flat-square&label=downloads&color=5b52ee)](https://github.com/tergride/poros/releases)
[![Windows 10 и 11](https://img.shields.io/badge/Windows-10%20%7C%2011-7354eb?style=flat-square)](#скачать)
[![Лицензия GPL-3.0](https://img.shields.io/badge/license-GPL--3.0-8a4be8?style=flat-square)](LICENSE)

[English](README.md) · **Русский**

[Скачать](#скачать) · [Возможности](#возможности) · [Для разработчиков](#для-разработчиков) · [Лицензия](#лицензия)

<img src="e2e/visual.spec.ts-snapshots/main-connected-chromium-win32.png" width="860" alt="Poros в простом режиме, подключено">

</div>

## Скачать

1. Скачайте `Poros-<version>-windows-amd64.zip` из [последнего выпуска](https://github.com/tergride/poros/releases/latest).
2. Распакуйте его в любую папку, где можно писать.
3. Запустите `Poros.exe`.

> [!NOTE]
> - Нужна 64-битная Windows 10 или 11, проверяется Poros на Windows 11. Ещё нужен WebView2 Runtime: в Windows 11 он встроен, а без него Poros предложит страницу загрузки.
> - Файлы не подписаны, поэтому Windows SmartScreen может остановить первый запуск: **Подробнее → Выполнить в любом случае**.
> - Для TUN нужны права администратора, и Poros запрашивает их через UAC, когда они понадобятся. Права получает только ядро, окно работает без них. Системный прокси работает без прав.

## Возможности

- **Простой режим:** мастер первого запуска, подписки и серверы с проверкой задержки, TUN и системный прокси по отдельности, пресеты маршрутизации со своими списками, проверка IP и утечки DNS.
- **Расширенный режим:** свои группы и профили, редактор профиля, цепочки, правила маршрутизации, конечные точки OpenVPN, OpenVPN|BY и OpenConnect, DNS с исключениями FakeIP, WARP, настройки входящих, TUN, протоколов, сети и безопасности, соединения, журнал и статистика трафика.
- **Протоколы:** VLESS с REALITY и XHTTP, VMess, Trojan, Shadowsocks и ShadowTLS, Hysteria и Hysteria2, TUIC, AnyTLS, WireGuard, Naive, SSH, Snell, SOCKS и HTTP, OpenVPN, OpenVPN|BY с белорусскими BTLS, belt и bash, OpenConnect, MASQUE. Подписки принимаются ссылками, в base64, Clash YAML и JSON sing-box или Xray.
- **Kill switch:** при обрыве соединения трафик VPN не уходит мимо сервера. По умолчанию он работает на время подключения, а можно оставить его включённым всегда. Он работает рядом с zapret и GoodbyeDPI: пока загружен их драйвер WinDivert, он работает в совместимом режиме: пропускает сырые пакеты TCP и UDP процесса Windows System, которыми драйвер отправляет пакеты заново, и отмечает это в заголовке окна.
- **Инструменты:** коды OTP, QR-коды, замер скорости, поиск Ctrl+K, горячие клавиши, резервные копии.
- **Система:** меню в трее с выбором пресета, запуск вместе с Windows, ссылки `poros://`, обновления.

<table>
  <tr>
    <td width="50%" align="center"><img src="e2e/visual.spec.ts-snapshots/wizard-1-mode-chromium-win32.png" alt="Мастер первого запуска"><br><sub>Мастер первого запуска</sub></td>
    <td width="50%" align="center"><img src="e2e/visual.spec.ts-snapshots/adv-profiles-chromium-win32.png" alt="Профили в расширенном режиме"><br><sub>Расширенный режим</sub></td>
  </tr>
  <tr>
    <td width="50%" align="center"><img src="e2e/visual.spec.ts-snapshots/adv-routing-chromium-win32.png" alt="Пресеты и правила маршрутизации"><br><sub>Пресеты и правила маршрутизации</sub></td>
    <td width="50%" align="center"><img src="e2e/visual.spec.ts-snapshots/dialog-ip-chromium-win32.png" alt="Проверка IP и утечки DNS"><br><sub>Проверка IP и утечки DNS</sub></td>
  </tr>
</table>

## Без установки

У Poros нет установщика. Его данные, включая профиль WebView2, хранятся в папке `config` рядом с `Poros.exe`. Чтобы удалить Poros, нажмите **Удалить следы** в настройках на странице «Помощь», а затем удалите папку. Так убирается то, что Poros добавил в Windows за пределами своей папки: запуск с Windows, ссылки `poros://`, задание Планировщика для прав при входе, ярлыки, правила брандмауэра Windows для его программ, сеть его TUN в списке сетей. Права администратора запрашиваются, только если без них не обойтись. Папка остаётся как есть, а Poros закрывается. Если папка доступна только для чтения, Poros сообщает об этом и закрывается. Для одного пользователя Windows запускается один Poros.

## Обновления

Откройте **Настройки → Помощь → Что нового**, чтобы без интернета прочитать об изменениях в установленной и прошлых версиях. Если вместе с обновлением пришло описание, нажмите **Что нового** в полосе обновления, чтобы прочитать его до установки.

Poros проверяет выпуски этого репозитория при запуске и каждые четыре часа, скачивает новую версию в фоне и ставит её, когда вы нажмёте **Перезапустить и обновить**. В разделе настроек «Помощь» автоматическую проверку можно выключить и включить бета-версии, здесь это пререлизы. Чтобы обновиться вручную, распакуйте новый архив поверх папки: папки `config` в нём нет, поэтому ваши данные останутся.

## Для провайдеров

Страница подписки может открыть Poros с этой подпиской. Ссылка — `poros://addsub/` и адрес подписки, в base64url без `=` на конце или как есть:

```js
const base64url = (text) =>
  btoa(String.fromCharCode(...new TextEncoder().encode(text))).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')

const link = 'poros://addsub/' + base64url(subscriptionUrl)
// или: 'poros://addsub/' + subscriptionUrl
```

Сам Poros ничего не добавляет: ссылка открывает окно добавления со вставленным адресом, а уже добавленную подписку предлагает обновить. Название после `#` в конце адреса (`https://example.com/sub#My%20VPN`, в том числе внутри base64) становится названием подписки навсегда и заменяет то, что провайдер передаёт в `Profile-Title`. Без него Poros показывает название провайдера и следует его изменениям. Poros принимает такие ссылки, когда их включил мастер первого запуска или **Настройки → Запуск**.

## Для разработчиков

### Сборка

[Desktop build](.github/workflows/desktop.yml) запускается при push в `dev`, кроме изменений только в README и `e2e/`. Когда workflow попадёт в ветку по умолчанию, его можно будет запускать и вручную. На странице запуска три дня доступны архивы `Poros-<платформа>-<SHA коммита>`. Тестовые сборки могут отличаться от опубликованного выпуска. У workflow нет прав на публикацию.

| Платформа | Пакет |
|---|---|
| `windows-amd64` | Портативный ZIP, самораспаковывающийся EXE и `latest.json` |
| `linux-amd64` | DEB для Intel и AMD x64, собранный на Ubuntu 24.04 |
| `darwin-amd64` | DMG для Mac с процессором Intel |
| `darwin-arm64` | DMG для Mac с Apple Silicon |

Сборки Linux и macOS экспериментальные. Используйте только тестовые данные. Системная блокировка трафика и автообновления на этих платформах пока недоступны. В ветке разработки системный прокси рассчитан на GNOME с GSettings и dconf, а также на Wi-Fi и Ethernet в macOS. macOS может запросить разрешение на изменение сетевых настроек. Через системный прокси идут только программы, которые учитывают его настройки. После аварийного завершения снова откройте Poros, чтобы вернуть прежние настройки. Приложение для Mac подписано ad hoc и не прошло нотаризацию Apple. macOS может заблокировать запуск. Чтобы собрать пакет и проверить связь с ядром из него, запустите `bash script/build_unix.sh` на соответствующей системе с инструментами и системными библиотеками из workflow.

В ветке разработки для TUN есть дополнительный сетевой помощник. Установите DEB на Linux или переместите Poros.app в `/Applications` на Mac. При первом включении TUN Poros предложит установить помощник. Управление доступно в «Настройки → Подключение». Система запрашивает разрешение отдельно на установку и на настройку сети. Помощник создаёт интерфейс и настраивает маршруты IPv4 и IPv6 и временный DNS. Ядро работает от вашего имени. Перед обновлением или удалением помощника отключитесь. Перед удалением Poros удалите помощник.

На Linux нужны `pkexec`, агент авторизации, `iproute2`, `nftables`, `/dev/net/tun` и локальный резолвер systemd-resolved с `resolvectl`. Poros не устанавливает эти компоненты и не заменяет ваш DNS-сервис. Для TUN выберите частные подсети со свободным соседним адресом. На обеих платформах TUN требует отключить Kill switch. Программы могут использовать собственный DNS и привязываться к другим интерфейсам. При обрыве туннеля трафик может пойти напрямую. Защита от утечек в этой сборке не гарантируется.

В ветке разработки ключ профиля хранится в Secret Service на Linux и в Связке ключей на macOS. Разблокируйте хранилище перед запуском Poros. При первом открытии программа переносит ключ из профиля беты. Перед обновлением сделайте резервную копию тестовых данных. Не открывайте перенесённый профиль старой версией. Для переноса в другую учётную запись используйте резервную копию с паролем. В прежних папках данных могут остаться копии со старым открытым ключом.

Для локальной сборки Windows нужны рабочая нагрузка C++ из VS 2022 Build Tools и WebView2 Runtime, а также Go, Rust с целевой платформой MSVC и Node.js. По умолчанию скрипт использует текущее окружение. Можно указать общую папку с инструментами в `go\go`, `gopath`, `rust` (внутри `rustup` и `cargo`) и `node`.

```powershell
script\build_windows.ps1 -Toolchain <папка>
```

Итог попадает в `deployment\windows-amd64`: `Poros.exe`, `PorosCore.exe`, `updater.exe` и `libcronet.dll`. Сборка без `POROS_VERSION` (`X.Y.Z`) остаётся без версии и сама не обновляется.

Чтобы повторить сборку из Actions в чистой копии репозитория, добавьте инструменты и `windres.exe` из MinGW в `PATH` и выполните команды в PowerShell 7. Упаковка в `deployment\release` работает без авторизации в GitHub. Проверка сверяет состав, размер и SHA-256 архива ZIP и его копию внутри EXE.

```powershell
script\release_windows.ps1 -PackageOnly
script\test_windows_package.ps1
```

### Команды

| Команда | Что делает |
|---|---|
| `npm run dev` | Только интерфейс в браузере на `http://127.0.0.1:1420`, оболочка заменена заглушкой |
| `npm run tauri dev` | Окно приложения, интерфейс перезагружается при каждом изменении |
| `npm run typecheck` | `vue-tsc` по интерфейсу |
| `npm test` | Vitest |
| `npm run e2e` | Playwright в Chromium без окна против dev-сервера |
| `cargo clippy --manifest-path src-tauri/Cargo.toml` | Проверяет оболочку линтером |

### Устройство

| Папка | Что в ней |
|---|---|
| `src` | Интерфейс: Vue 3, TypeScript, Tailwind CSS, компоненты shadcn-vue, шрифты и картинки |
| `src-tauri` | Оболочка Tauri 2 на Rust: окно, трей, папка данных, мост к ядру |
| `core` | Ядро на Go: подписки, ссылки, конфигурации sing-box и Xray-core, подключение, проверка серверов, защита Kill switch, обновление |
| `third_party` | Копии модулей Go с правкой, которая нужна Poros, подробнее в его [README](third_party/README.md) |
| `e2e` | Проверки интерфейса на Playwright |
| `res` | Значки трея и JSON-схема sing-box |
| `script` | `build_windows.ps1` собирает портативную папку, `build_unix.sh` упаковывает Linux и macOS, `get_desktop_packages.ps1` проверяет артефакты Actions, `release_windows.ps1` публикует настольные сборки, `gen_schema.sh` заново создаёт `res/schema/sing-box.json` |

### Ядро и приложение

`Poros.exe` запускает `PorosCore.exe` из своей папки и общается с ним через именованный канал со случайным именем, который создаёт сам, только с одним экземпляром. Оба говорят на JSON-RPC 2.0, по одному сообщению в строке, и ядро ничего не отвечает до приветствия с токеном, который получило в командной строке. Интерфейс обращается к ядру только через оболочку. Методы и события ядра — типы Go в `core/engine/api.go`; `go tool tygo generate` в `core` записывает их в `src/platform/core-types.ts`, а модель сервера из `core/profile/profile.go` — в `src/platform/profile-types.ts`. Для `npm run tauri dev` переменная `POROS_CORE_PATH` указывает на собранный `PorosCore.exe`.

### Выпуски

Нужны PowerShell 7.4 или новее и авторизация в GitHub CLI. Команда `script\release_windows.ps1 -Toolchain <папка> -DesktopRun <номер запуска> -DryRun` проверяет четыре пакета успешного Desktop build для HEAD, сверяет SHA-256 с GitHub и заметки на двух языках с `CHANGELOG.md`. Версия должна совпадать с `src-tauri/Cargo.toml`. Без номера запуска `-DryRun` собирает Windows локально.

Для публикации уберите `-DryRun`. Бета выходит с `-Beta` из чистой ветки `dev`, обычная версия из `main`. Ветка должна совпадать с удалённой. Скрипт загружает в черновик ZIP, EXE и `latest.json` для Windows, DEB для Linux и два DMG для Mac. Публикация происходит после проверки всех шести файлов. При переводе беты с тем же коммитом в обычный выпуск файлы сохраняются.

## Лицензия

© 2026 Tergride. Файл метаданных AppStream для Linux доступен по CC0-1.0.

Project Poros распространяется под лицензией GPL-3.0: см. [LICENSE](LICENSE).

Интерфейс использует шрифты [Onest](https://github.com/googlefonts/onest), [Unbounded](https://github.com/googlefonts/unbounded) и [JetBrains Mono](https://github.com/JetBrains/JetBrainsMono) под SIL Open Font License 1.1 и показывает флаги стран частью Noto Color Emoji (SIL Open Font License 1.1). Шрифты и тексты лицензий первых трёх лежат в `src/assets/fonts`.

[`THIRD-PARTY-NOTICES.txt`](THIRD-PARTY-NOTICES.txt) перечисляет проекты, которые входят в Poros, с их лицензиями. В архиве выпуска он также перечисляет все crates Rust, пакеты npm и модули Go сборки с файлами их лицензий.
