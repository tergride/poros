# Changelog

## 0.14.0-beta.1

<!-- ru -->
- **Linux и macOS.** Используйте тестовые данные. Работа сети и защита ключей пока экспериментальны. Обновляйте Poros вручную. Linux рассчитан на Ubuntu 24.04 x64 с GNOME. На macOS 13 и новее система может заблокировать запуск из-за подписи ad hoc без нотаризации Apple.
- **Перед обновлением** отключите VPN и сделайте резервную копию с паролем. С версии 0.13.x и более ранних перейдите на бету вручную. В Windows с 0.14.0-alpha.1 бета доступна при включённой настройке «Получать бета-версии».
- **Режимы Windows.** Прокси и System работают без службы и прав администратора. Для TUN установите или обновите подписанный сетевой компонент по запросу Poros. На ПК доступен один TUN. Если раньше были включены и System, и TUN, Poros выберет TUN и сообщит об этом.
- **Профили Windows.** По умолчанию новые данные открыты для всех, кто может прочитать папку. Для шифрования профилей и настроек задайте мастер-пароль. Старые данные DPAPI сначала откройте под прежней учётной записью на исходном ПК. Обратный переход на старый формат не поддерживается.
- **Восстановление TUN.** В Windows команда «Помощь → Сбросить» сохраняет Kill switch при перезапуске ядра и восстанавливает туннель. При временной ошибке создания адаптера Poros повторяет попытку.
- **Защита подключения.** До подтверждения Kill switch трафик может идти напрямую. Если Poros не смог подтвердить остановку, повторно нажмите «Стоп». Poros перепроверит службу, адаптер и снятие блокировки. При частых переключениях возможны тайм-ауты коротких запросов.
- **Задержка сервера.** Если подписка или правка профиля изменила параметры активного сервера, Poros показывает задержку текущего соединения с подсказкой. Сортировка и очистка обновлённого профиля этот замер не учитывают.
- **Подмена TLS.** Настройки сохранены. Перед подключением Poros предложит продолжить без подмены один раз или отменить запуск. Обычный TLS и SNI работают.

<!-- en -->
- **Linux and macOS.** Use test data. Networking and key storage are experimental. Update Poros manually. Linux targets Ubuntu 24.04 x64 with GNOME. On macOS 13 or later, the system may block the app because it is ad hoc signed without Apple notarization.
- **Before updating**, disconnect the VPN and make a password-protected backup. From 0.13.x or earlier, install the beta manually. On Windows, 0.14.0-alpha.1 can find the beta when beta updates are enabled.
- **Windows modes.** Proxy and System work without a service or administrator rights. For TUN, install or update the signed network component when prompted. Only one TUN can run per PC. If you previously enabled both System and TUN, Poros selects TUN and shows a notice.
- **Windows profiles.** By default, anyone with access to the folder can read new data. Set a master password to encrypt profiles and settings. Open older DPAPI data on the original PC under the original account first. Switching back to the old format is unsupported.
- **TUN recovery.** On Windows, **Help → Reset** keeps the kill switch active while restarting the core and restores the tunnel. Poros retries adapter creation after a temporary device error.
- **Connection protection.** Traffic may go directly to the network until the kill switch is confirmed. If Poros cannot confirm shutdown, press **Stop** again. Poros rechecks the service, adapter, and removal of the network block. Short requests may time out during frequent switching.
- **Server latency.** If a subscription update or profile edit changes the active server settings, Poros shows the current connection’s latency with a tooltip. Sorting and cleanup ignore that measurement for the updated profile.
- **TLS spoofing.** Poros keeps the settings and asks you to connect without spoofing once or cancel. Regular TLS and SNI still work.

## 0.14.0-alpha.1

<!-- ru -->
- **Альфа для тестирования.** Скачайте альфу вручную. Используйте тестовые данные и отдельную папку. Полные проверки утечек и стабильности ещё впереди.
- **macOS 13 и новее.** Для Apple Silicon выберите `darwin-arm64.dmg`, для Intel — `darwin-amd64.dmg`. Защита ключей и сеть пока экспериментальны. Приложение подписано ad hoc без нотаризации Apple. macOS может заблокировать запуск.
- **Linux и macOS.** Linux рассчитан на Ubuntu 24.04 x64 с GNOME. Автообновления на обеих системах недоступны. Перед переходом отключите VPN и сохраните резервную копию с паролем.
- **Режим подключения.** В окне и трее выбирается один из трёх режимов. Если раньше были включены и System, и TUN, Poros сохранит TUN и покажет уведомление.
- **Windows.** Локальный прокси и System работают без службы и прав администратора. Для TUN установите подписанный сетевой компонент в настройках подключения или по запросу. Он общий для всех пользователей компьютера. Одновременно доступен один TUN.
- **Переносимость.** Новые профили Windows хранятся открыто. Любой, у кого есть доступ к папке, может прочитать реквизиты. Для шифрования профилей и настроек задайте мастер-пароль. Старые данные DPAPI сначала откройте под исходной учётной записью на прежнем ПК. Старые версии не поддерживают новый формат.
- **Подмена TLS.** Настройки сохранены. Перед подключением Poros предложит продолжить без подмены один раз или отменить запуск. Обычный TLS и SNI продолжают работать.
- **Защита подключения.** До подтверждения Kill switch трафик может идти напрямую. Если снятие блокировки не подтверждено, нажмите «Стоп» ещё раз. До подтверждения Poros отложит обновление, восстановление из копии и смену защиты профиля.
- **Исправления.** Уточнены повторные подключения при смене сети, обработка обновлений, очистка следов, импорт пресетов и восстановление правил. При ошибке записи Poros сохраняет счётчики трафика для повторной попытки.

<!-- en -->
- **Alpha for testing.** Download the alpha manually. Use test data in a separate folder. Full leak and stability tests are still pending.
- **macOS 13 or later.** Choose `darwin-arm64.dmg` for Apple Silicon or `darwin-amd64.dmg` for Intel. Networking and key storage are experimental. The app is ad hoc signed without Apple notarization, so macOS may block it.
- **Linux and macOS.** Linux targets Ubuntu 24.04 x64 with GNOME. Both platforms require manual updates. Disconnect the VPN and make a password-protected backup before upgrading.
- **Connection mode.** Choose one of three modes in the window or tray. If you previously used both System and TUN, Poros keeps TUN and shows a notice.
- **Windows.** Local proxy and System work without a service or administrator rights. For TUN, install the signed network component when prompted or in Connection settings. All users share the component and only one TUN can run at a time.
- **Portability.** New Windows profiles are unencrypted. Anyone with access to the folder can read credentials. Set a master password to protect profiles and settings. Open older DPAPI data on the original PC under the original account first. Earlier versions do not support the new format.
- **TLS spoofing.** Poros keeps the settings and asks you to connect without spoofing once or cancel. Regular TLS and SNI still work.
- **Connection protection.** Traffic may go directly to the network until the kill switch is confirmed. If Poros cannot confirm that the block was removed, press **Stop** again. Updates, backup restores, and changes to profile protection wait for confirmation.
- **Fixes.** Improved reconnection after network changes, update handling, cleanup, preset imports, and rule restoration. Poros keeps traffic counters for a retry if a write fails.

## 0.13.1

<!-- ru -->
- **Linux — бета для Ubuntu 24.04 x64 с GNOME.** Обновления устанавливаются вручную.
- **Сборки для macOS остаются экспериментальными.** Используйте только тестовые данные. Сетевые функции и защита ключей ещё проходят проверку. Автообновления недоступны. Нужна macOS 13 Ventura или новее. Приложение подписано ad hoc без нотаризации Apple, поэтому macOS может заблокировать запуск.
- **Перед обновлением** отключитесь от VPN. На Linux и macOS сделайте резервную копию с паролем. В новой версии перед запуском TUN обновите сетевой помощник в разделе «Настройки → Подключение».
- **TUN на Mac.** Исправлены маршруты, из-за которых мог пропадать доступ к серверу. Kill switch теперь учитывает активные конечные точки, включая резервные адреса OpenVPN. На время сеанса для программ вашей учётной записи разрешается до 32 точных сочетаний IP-адреса, порта и протокола. При превышении лимита подключение не запускается.
- **Задержка.** Замер через профиль заканчивается при получении первых заголовков ответа тестового сайта, в том числе при переадресации. Время следующего запроса больше не прибавляется. Результат может превышать обычный ping до сервера.
- **Подписки и профили.** При переадресации Poros не передаёт ссылку подписки в Referer. После смены протокола, хоста или порта перестаёт отправлять HWID и сведения об устройстве. Исправлен импорт профилей OpenVPN, WireGuard и Shadowsocks.
- **Подключение.** Исправлены повторное подключение, вход в F5 через браузер и восстановление системного прокси. Повторная ошибка запуска теперь видна, даже если предыдущее уведомление закрыли.
- **Интерфейс.** Сохранение пресета больше не затирает новые правки DNS и WARP. Исправлены устаревшие результаты тестов после правки профиля и показ QR-кодов и ссылок от предыдущего выбора.

<!-- en -->
- **Linux beta for Ubuntu 24.04 x64 with GNOME.** Install updates manually.
- **macOS builds remain experimental.** Use test data only. Networking and key storage are still being tested. Automatic updates are unavailable. Macs require macOS 13 Ventura or later. The app is ad hoc signed without Apple notarization, so macOS may block it.
- **Before updating**, disconnect from the VPN. On Linux and macOS, make a password-protected backup. In the new version, update the network helper in Settings → Connection before starting TUN.
- **TUN on Mac.** Fixed routes that could make the server unreachable. The kill switch now accounts for active endpoints, including backup OpenVPN addresses. During the session, apps under your account can reach up to 32 exact combinations of IP address, port, and protocol. The connection will not start if this limit is exceeded.
- **Latency.** The test through a profile ends when the test site returns its first response headers, including redirects. The test no longer follows redirects. The result can exceed the time it takes to ping the server directly.
- **Subscriptions and profiles.** Poros omits the subscription URL from the Referer header on redirects. Once the scheme, host, or port changes, Poros stops sending the HWID and device details. Fixed imports for OpenVPN, WireGuard, and Shadowsocks profiles.
- **Connections.** Fixed reconnection, browser sign-in for F5, and system proxy restoration. If a connection fails again after you dismissed the previous alert, Poros now shows the error again.
- **Interface.** Saving a preset no longer overwrites newer DNS and WARP edits. Fixed stale test results after profile edits and QR codes and links that could appear for a previous selection.

## 0.13.0

<!-- ru -->
- **Linux — бета для Ubuntu 24.04 x64 с GNOME.** Обновления устанавливаются вручную.
- **Сборки для macOS остаются экспериментальными.** Используйте только тестовые данные. Сетевые функции и защита ключей ещё проходят проверку. Автообновления недоступны. Нужна macOS 13 Ventura или новее. Приложение подписано ad hoc без нотаризации Apple, поэтому macOS может заблокировать запуск.
- **Перед обновлением** отключитесь вручную. На Linux и macOS сделайте резервную копию с паролем. При первом запуске Poros перенесёт ключ профиля в Secret Service или Связку ключей. Разблокируйте хранилище и не открывайте перенесённый профиль старой версией.
- **Kill switch** теперь работает в режимах «Выключен» и «При подключении». Вместо «Всегда» Poros выберет «При подключении» и один раз предупредит об этом. До подтверждения защиты и после ручной остановки трафик может идти напрямую.
- **На Linux и macOS** появились системный прокси, TUN с сетевым помощником, автозапуск и экспорт файлов. В Linux системный прокси рассчитан на GNOME. При остановке помощника блокировка TUN снимается.
- **На Mac** для защиты TUN нужно отдельно разрешить сброс состояний PF. При каждом включении защиты он может прервать соединения всех программ и пользователей.
- **При первом запуске** мастер предлагает выбрать режим интерфейса и параметры запуска. В Windows здесь же можно зарегистрировать ссылки `poros://`. Настройка «Восстанавливать подключение при запуске» возвращает прежний сервер, только если при выходе соединение было активно.
- **Подключения.** Обновлены sing-box до 1.15.0-beta.6 и Xray-core до 26.12.22. Каждый пир WireGuard импортируется отдельным профилем. Для VLESS появились отдельные настройки Multiplex Xray. В OpenConnect появился вход в F5 через SAML. При первом подключении к F5 с TUN блокировка включается после входа.

<!-- en -->
- **Linux beta for Ubuntu 24.04 x64 with GNOME.** Install updates manually.
- **macOS builds remain experimental.** Use test data only. Networking and key storage are still being tested. Automatic updates are unavailable. Macs require macOS 13 Ventura or later. The app is ad hoc signed without Apple notarization, so macOS may block it.
- **Disconnect manually before updating.** On Linux and macOS, make a password-protected backup. On first launch, Poros moves the profile key to Secret Service or Keychain. Unlock the key store and avoid opening the migrated profile in older versions.
- **Kill switch** now offers Off and While connected. Poros switches Always to While connected and shows a one-time notice. Traffic may go directly to the internet before protection is confirmed and after you stop the connection manually.
- **Linux and macOS** now support the system proxy, TUN with a network helper, launch at login, and file exports. On Linux, system proxy support targets GNOME. If the helper stops, the TUN block is lifted.
- **On a Mac**, protecting TUN requires separate permission to reset PF states. Each time protection starts, the reset can interrupt connections for all apps and users.
- **First-time setup** now covers the interface mode and startup options. On Windows, you can also register `poros://` links here. Restore connection on startup reconnects to the previous server only if the connection was active when you quit.
- **Connections.** Updated sing-box to 1.15.0-beta.6 and Xray-core to 26.12.22. Each WireGuard peer imports as a separate profile. VLESS now has separate Xray Multiplex settings. OpenConnect supports F5 SAML sign-in. On the first F5 connection with TUN, blocking starts after sign-in.

## 0.12.0

<!-- ru -->
- **Linux и macOS — экспериментальные сборки.** Используйте только тестовые данные. Системный прокси, TUN, Kill switch, защита секретов и автообновления ещё не готовы. Приложение для Mac подписано ad hoc без нотаризации Apple. macOS может заблокировать запуск.
- **Скачивание.** Для Windows x64 доступны EXE и ZIP, для Ubuntu 24.04 x64 — DEB. На Mac с Intel выбирайте DMG с пометкой darwin-amd64, на Apple Silicon — darwin-arm64.
- **При первом запуске на Linux и macOS** закройте прежнюю версию. Poros скопирует профиль в новую папку и сохранит исходник. Если в обеих папках есть данные, откроется новый профиль с предупреждением.
- **В «Настройках → Помощь»** появились сведения об авторе и ссылки на сайт, документацию, исходный код, поддержку и выпуски. В свойствах файлов Windows теперь указаны версии и назначение компонентов.

<!-- en -->
- **Linux and macOS builds are experimental.** Use test data only. System proxy, TUN, Kill switch, secret storage, and automatic updates are not ready for use. The Mac app is ad hoc signed without Apple notarization. macOS may block it.
- **Downloads.** Windows x64 users can choose the EXE or ZIP. The DEB targets Ubuntu 24.04 x64. On a Mac, choose the darwin-amd64 DMG for Intel or darwin-arm64 for Apple Silicon.
- **Before starting Poros on Linux or macOS**, close the previous version. Poros copies your profile to a new folder and keeps the original. If both folders already contain data, Poros opens the new profile and shows a warning.
- **Settings → Help** now shows the author and links to the website, documentation, source code, support, and releases. Windows file properties now identify each component and its version.

## 0.11.0

<!-- ru -->
- **Что нового** в разделе «Настройки → Помощь» показывает историю версий на языке интерфейса. Читать её можно без интернета. После обновления окно само не открывается.
- **Перед установкой обновления** нажмите «Что нового» в полосе обновления, чтобы узнать, что изменилось. Ссылка появляется, если у скачанной версии есть описание.

<!-- en -->
- **What's new** in Settings → Help shows the release history in your interface language. You can read it offline. The window stays closed after an update until you open it.
- **Before installing an update**, select “What's new” in the update banner to see what changed. The link appears when the downloaded update includes release notes.

## 0.10.2

<!-- ru -->
- **Большие списки серверов и профилей** открываются быстрее. Результаты проверки задержки появляются небольшими порциями, а поиск и выделение работают по всему списку.
- **Индикаторы загрузки** появились в редакторе профиля, журнале, соединениях и статистике. Во время обновления подписок можно переходить между разделами без потери прогресса.
- **Проверка задержки** показывает, сколько серверов уже проверено. В простом режиме её можно остановить повторным нажатием кнопки.

<!-- en -->
- **Large server and profile lists** open faster. Latency results appear in small batches, and search and selection work across the entire list.
- **Loading indicators** now appear in the profile editor, logs, connections, and statistics. You can switch sections during subscription updates without losing track of progress.
- **Latency checks** now show how many servers have been tested. In simple mode, press the button again to stop the check.

## 0.10.1

<!-- ru -->
- **sing-box** обновлён до 1.15.0-beta.4. Исправлено зацикливание при обработке TCP в режиме TUN. Тайм-аут одного DNS-запроса больше не прерывает другие запросы на том же соединении.
- **Импорт профилей sing-box** распознаёт настройку фрагментации TLS и в новом формате `"fragment": "segment"`, и в прежнем `"fragment": true`.

<!-- en -->
- **sing-box** has been updated to 1.15.0-beta.4. This fixes a loop in TCP packet processing in TUN mode. A DNS query timeout no longer interrupts other queries on the same connection.
- **Importing sing-box profiles** now supports both the new `"fragment": "segment"` setting for TLS fragmentation and the previous `"fragment": true` format.

## 0.10.0

<!-- ru -->
- **Исключения FakeIP** в расширенных настройках DNS позволяют приложениям получать настоящие IP-адреса выбранных доменов. Укажите `example.com` для одного домена или `*.example.com` для домена и всех его поддоменов.
- **DNS для исключений** можно задать отдельно. Запросы к этим серверам идут напрямую даже в режиме «Всё через сервер». По умолчанию Poros использует DNS для прямого трафика. Если правила пресета могут заблокировать соединение или направить его через прокси, Poros сохраняет FakeIP.
- **Kill switch в режиме «При подключении»** быстрее включает защиту при старте TUN. До включения защиты часть трафика всё ещё может пройти напрямую. Если защита нужна до нажатия «Старт», выберите «Всегда» и запустите Poros с правами администратора.

<!-- en -->
- **FakeIP exceptions** in advanced DNS settings let apps receive real IP addresses for selected domains. Enter `example.com` for one domain or `*.example.com` for the domain and all its subdomains.
- **DNS servers for exceptions** can be set separately. Queries go directly to these servers even when “All through the server” is selected. By default, Poros uses the DNS servers for direct traffic. If preset rules could block a connection or route it through a proxy, Poros keeps FakeIP enabled for that domain.
- **The kill switch in “While connected” mode** activates sooner when TUN starts. Some traffic can still go directly before protection takes effect. If you need protection before pressing Start, select “Always” and run Poros as an administrator.

## 0.9.2

<!-- ru -->
- **Окно Poros** больше не теряет нажатия и перетаскивания при запуске ядра с правами администратора, в том числе после обновления.

<!-- en -->
- **The Poros window** no longer misses clicks or drags while the core starts with administrator privileges, including after an update.

## 0.9.1

<!-- ru -->
- **Меню в трее** больше не перестаёт реагировать на команды, включая «Выход», после длительной работы Poros.

<!-- en -->
- **The system tray menu** now keeps responding to commands, including “Exit,” even after Poros has been running for days.

## 0.9.0

<!-- ru -->
- **Профили VLESS через Xray** теперь сохраняют при импорте и редактировании ключ проверки REALITY (`pqv`) и список допустимых имён в сертификате TLS (`vcn`). В настройках безопасности профиля можно включить «Доверять корням Windows». По умолчанию эта настройка выключена.
- **Проверка задержки** сохраняет успешные измерения, если во время проверки сменилась сеть. При неполной проверке Poros объясняет причину и пропускает автоматическое удаление и сортировку серверов. Если Xray не запустился, Poros всё равно проверяет серверы, которым достаточно sing-box.
- **Подписки** сохраняют прежний список серверов, если провайдер отклонил обновление из-за ограничения по устройствам. Poros показывает причину отказа.
- **Импорт Shadowsocks** распознаёт названия шифров `chacha20-poly1305` и `xchacha20-poly1305` в ссылках, Clash и Xray JSON.
- **Сетевые ядра** обновлены до sing-box 1.15.0-alpha.18 и Xray-core 26.11.9.

<!-- en -->
- **VLESS profiles using Xray** now retain the REALITY verification key (`pqv`) and the list of accepted TLS certificate names (`vcn`) when imported or edited. You can turn on “Trust Windows roots” in the profile’s security settings. It is off by default.
- **Latency tests** keep successful measurements if the network changes during a test. When a test is incomplete, Poros explains why and skips automatic server removal and sorting. If Xray fails to start, Poros still tests servers that can use sing-box alone.
- **Subscriptions** keep the existing server list when a provider rejects an update because of a device restriction. Poros shows the reason for the rejection.
- **Shadowsocks imports** recognize the cipher names `chacha20-poly1305` and `xchacha20-poly1305` in links, Clash configurations, and Xray JSON.
- **The network cores** have been updated to sing-box 1.15.0-alpha.18 and Xray-core 26.11.9.

## 0.8.1

<!-- ru -->
- **Kill switch в режиме TUN** сохраняет блокировку трафика при перезапуске защитного процесса. Начиная с 0.8.1 Poros отменяет установку обновления, если не удаётся сохранить защиту.
- **Активный профиль** остаётся виден в окне и трее, даже если в списке выбран другой сервер. Если профиль удалён, Poros сообщает об этом и позволяет подключиться к другому серверу.
- **При запуске Poros** можно повторить загрузку данных после ошибки. Повторное нажатие «Старт» во время подключения больше не запускает второе подключение.
- **Настройки группы** сохраняются целиком вместе с названием и ссылкой подписки. Исправлен ввод своего интервала обновления.
- **При обновлении подписки** Poros точнее различает учётные записи на одном сервере. Запоздалый ответ больше не заменяет список серверов, если подписка уже изменилась.
- **Резервные копии** с неполными группами серверов Poros отклоняет до восстановления. Исправлен повторный импорт больших пресетов из файлов.
- **Счётчики трафика** после сброса во время подключения учитывают только новый трафик. Результаты тестов скорости и задержки больше не путаются при смене сервера или повторном запуске теста.
- **При поиске адреса через DNS over HTTPS** Poros пропускает фиктивные адреса и проверяет остальные записи в том же ответе.

<!-- en -->
- **The kill switch in TUN mode** keeps traffic blocked while the protection process restarts. Starting with 0.8.1, Poros cancels an update if it cannot keep the kill switch active during installation.
- **The active profile** stays visible in the window and system tray even when you select another server. If you delete the active profile, Poros tells you and lets you connect to another server.
- **At startup**, you can retry loading data after an error. Clicking "Start" again while connecting no longer starts a second connection.
- **Group settings** are saved together with the group name and subscription link. You can now edit a custom update interval reliably.
- **Subscription updates** distinguish accounts on the same server more accurately. A delayed response no longer replaces the server list if the subscription has changed.
- **Backups** with incomplete server groups are rejected before restoration. Large presets exported to files can be imported again.
- **Traffic counters** now count only new traffic after a reset during an active connection. Switching servers or restarting a test no longer mixes up speed and latency results.
- **DNS over HTTPS lookups** now skip fake addresses and check the remaining records in the same response.

## 0.8.0

<!-- ru -->
- **Kill switch на время обновления:** пока Poros ставит обновление, Kill switch больше не снимается, и трафик VPN не уходит напрямую. С System прокси Windows остаётся на Poros, а с TUN Windows на это время закрывает весь интернет, кроме локальной сети. Новая версия после запуска забирает защиту себе. Окно «Перезапустить и обновить?» говорит об этом. Это работает для обновлений, начатых из 0.8.0 и новее: обновление с 0.7.0 до 0.8.0 ещё снимает Kill switch.
- **Редактор простого пресета** с несохранёнными изменениями перед уходом — через «Пресеты», «Отмена» или любой другой переход — спрашивает: сохранить и выбрать пресет, уйти без сохранения или остаться. Если сохранённый пресет не удалось выбрать, редактор говорит об этом и остаётся открытым.
- **Вид правила «Сайт» теперь называется «Домен»:** такое правило подходит к домену и всем его поддоменам.
- **Удаление следов Poros** находит его ярлыки на рабочем столе и в меню «Пуск», даже если Poros запущен по короткому пути вида `C:\PROGRA~1\…`.

<!-- en -->
- **The kill switch through an update:** while Poros installs an update, the kill switch is no longer lifted, and VPN traffic does not go out directly. With System the Windows proxy stays on Poros, and with TUN Windows closes the whole internet except the local network meanwhile. The new version takes the protection over once it starts. The "Restart and update?" dialog says so. This works for updates started from 0.8.0 on: the update from 0.7.0 to 0.8.0 still lifts the kill switch.
- **The simple preset editor** with unsaved changes asks before leaving — through "Presets", "Cancel" or any other way: save and choose the preset, leave without saving, or stay. If the saved preset could not be chosen, the editor says so and stays open.
- **The "Site" rule kind is now "Domain":** such a rule matches a domain and all its subdomains.
- **Cleanup of Poros traces** finds its desktop and Start menu shortcuts even when Poros runs from a short 8.3 path such as `C:\PROGRA~1\…`.

## 0.7.0

<!-- ru -->
- **Тест задержки через VPN-туннели** (OpenVPN, OpenVPN|BY, OpenConnect, WireGuard) больше не пишет «нет ответа» в сетях, которые не выпускают DNS на порт 53: адрес страницы ищется через туннель и обычным DNS, и DoH. Поиск адреса в задержку не входит, она показывает сам запрос через сервер, как при подключении.
- **Сервер, к которому Poros подключён,** в тестах задержки, скорости и IP проверяется через само подключение. Раньше тест открывал к нему второй туннель, и сервер мог выкинуть подключение. Задержка текущего подключения ищет адреса через его DNS.
- **Тест скорости через VPN-туннели** без подключения больше не падает с «endpoint is not ready yet»: он ждёт, пока туннель поднимется, и ищет адреса через него.
- **Полный тест скорости,** если ни один сервер speedtest.net не отвечает (их порт 8080 бывает закрыт), меряет загрузку и отдачу тестом Cloudflare по HTTPS. Вместо «0,00 Кбит/с» без данных теперь ошибка.
- **Редакторы с несохранёнными изменениями** — профиль, группа, правило, списки пресета, домены регистрации WARP, кэш и тайм-ауты DNS, свой объект DNS, клавиши меню и коды OTP — перед закрытием спрашивают: закрыть без сохранения или сохранить. Без изменений они закрываются сразу.
- **Проверка профиля** в редакторе объясняет, почему профиль не запустится, на языке интерфейса и называет поле так же, как форма.

<!-- en -->
- **The delay test through VPN tunnels** (OpenVPN, OpenVPN|BY, OpenConnect, WireGuard) no longer shows "no response" on networks that let no DNS out on port 53: the address of the page is looked up through the tunnel by plain DNS and DoH at once. The lookup is left out of the delay, which shows the request through the server alone, as with a connection.
- **The server Poros is connected to** is tested for delay, speed and IP through the connection itself. The test used to open a second tunnel to it, and the server could drop the connection. The delay of the current connection looks addresses up with its own DNS.
- **The speed test through VPN tunnels** without a connection no longer fails with "endpoint is not ready yet": it waits for the tunnel to come up and looks addresses up through it.
- **The full speed test,** when no speedtest.net server answers (their port 8080 may be shut), measures download and upload with the speed test of Cloudflare over HTTPS. A test that got no data now shows an error instead of "0.00 Kbps".
- **Editors with unsaved changes** — profile, group, rule, preset lists, WARP registration domains, DNS cache and timeouts, own DNS object, menu keys and OTP codes — ask before closing: close without saving or save. Without changes they close at once.
- **The profile check** in the editor tells why a profile will not start in the language of the interface and names the field as the form does.

## 0.6.0

<!-- ru -->
- **Самораспаковывающийся архив:** рядом с zip у выпуска есть `Poros-0.6.0-windows-amd64.exe`. Он распаковывает Poros в выбранную папку, по умолчанию `%LOCALAPPDATA%\Programs\Poros`, и по желанию создаёт ярлыки на рабочем столе и в меню «Пуск». В реестр он ничего не пишет. Обновление из самого Poros работает как раньше.
- **Удаление следов Poros:** кнопка в «Помощи» в обоих режимах убирает то, что Poros оставил в Windows вне своей папки: автозапуск, ссылки `poros://`, ярлыки, правила брандмауэра, задачу планировщика, оставшийся адаптер TUN и профиль его сети. Папка и данные не трогаются, после этого её можно просто удалить.
- **Настройки расширенного режима применяются сразу,** как в простом: общей кнопки «Сохранить» больше нет. Карточки с полями ввода применяются своей кнопкой «Применить», а «Отменить» сбрасывает правки. Если ядро не приняло значение, переключатель возвращается назад, а карточка показывает причину. Уход со страницы с неприменённой карточкой спрашивает, применить или уйти без сохранения.
- **Настройка «Давать права администратора при автозапуске» убрана:** то же даёт «Запускать с правами администратора» после одного запроса UAC. Задача планировщика от прежних версий удаляет себя при следующем запуске. Остальные настройки остаются как были.
- **Обычная учётная запись Windows:** если в запросе UAC ввели пароль другого администратора, ядро с TUN и Kill switch больше не завершается само, и подключение остаётся.
- **Сообщения провайдера:** подписка показывает сообщение, которое присылает провайдер, а меню её группы открывает в браузере сайт провайдера и его поддержку. Открываются только адреса http и https.
- **Локальный прокси** с адресом и ссылками для копирования открывается из меню приложения и с экрана подключения в обоих режимах.
- **Программа для правила** выбирается из запущенных: кнопка в поле значения открывает окно «Запущенные программы» с поиском. В правило попадает имя файла или полный путь, смотря по виду правила.
- **Копия любого пресета:** у своих пресетов в меню «…» есть «Создать копию», в простом режиме и в «Маршрутизации». Копия повторяет сохранённый пресет, копия расширенного пресета остаётся расширенной.
- **График скорости** в «Соединениях» и «Статистике» получил легенду с текущими скоростями, оси скорости и времени за последнюю минуту и подсказку со скоростями выбранной секунды при наведении или стрелками.
- **Подсказки при наведении** во всём приложении теперь одного вида и не выходят за окно. Полный текст обрезанного имени показывается, только когда оно действительно обрезано.
- **Поиск Ctrl+K** в расширенном режиме открывает страницу настроек сразу на найденной настройке.
- **Узкое окно и крупный текст:** длинные имена заканчиваются многоточием и больше не раздвигают экраны, меню и списки помещаются в окно, правила в узкой карточке занимают две строки, а кнопки редактора пресета переносятся на вторую строку.
- **Размеры и скорости,** которые округляются до 1024, показываются в следующей единице: «1 МБ/с» вместо «1 024 КБ/с».
- **Коды OTP,** которые истекли, пока вкладка была закрыта, больше не показываются с «0 с».
- **OpenVPN|BY:** профили и конечные точки для серверов OpenVPN|BY с белорусской криптографией — BTLS, belt и bash. Poros сам узнаёт такой `.ovpn`. Ключ bign под паролем открывается паролем из профиля, а при неверном пароле «Старт» останавливается и называет сервер.
- **`.ovpn` с ключами в отдельных файлах** больше не отказывает при импорте: профиль открывается в редакторе, ключи и сертификаты выбираются кнопкой «Из файла…». Конечная точка из такого файла показывает, каких данных не хватает.
- **Строка `cipher` в `.ovpn`:** конфиги с ней, а это большинство файлов, больше не падают при «Старте».
- **Секреты зашифрованы:** пароли, ключи, ссылки подписок, секреты OTP, пароль локального прокси и ключи WARP больше не лежат в данных Poros открытым текстом. Их защищает DPAPI Windows для этого компьютера.
- **Папка на другом компьютере** открывается без секретов. Такие серверы помечены ключом, а у подписки без ссылки есть кнопка «Ввести ссылку». При неудачном «Старте» Poros подсказывает, куда ввести данные: ссылку подписки, профиль в редакторе или резервную копию. Коды OTP без секрета ждут, пока его введут.
- **Резервная копия с паролем:** если в копии есть секреты, её можно целиком зашифровать паролем (AES-256-GCM, ключ из пароля получается Argon2id). При восстановлении Poros спросит пароль. Копия без пароля работает как раньше.
- **Пресеты** остаются в том порядке, в котором их создали.
- **Баннеры** в узком окне переносят кнопки под текст.

<!-- en -->
- **A self-extracting archive:** next to the zip, each release has `Poros-0.6.0-windows-amd64.exe`. It unpacks Poros into a folder you choose, `%LOCALAPPDATA%\Programs\Poros` by default, and can add shortcuts on the desktop and in the Start menu. It writes nothing to the registry. Updates from within Poros work as before.
- **Remove Poros traces:** a button in Help in both modes removes what Poros left in Windows outside its folder: autostart, `poros://` links, shortcuts, firewall rules, the Task Scheduler task, a leftover TUN adapter and the profile of its network. The folder and the data stay untouched, so the folder can simply be deleted afterwards.
- **Advanced settings apply at once,** as in the simple mode: the page-wide Save is gone. Cards with typed fields apply with their own "Apply", and "Discard" drops the edits. When the core refuses a value, the switch goes back and the card shows why. Leaving a page with an unapplied card asks whether to apply or leave without saving.
- **The "Give administrator rights at autostart" setting is removed:** "Run with administrator rights" gives the same after a single UAC prompt. A Task Scheduler task left by an earlier version removes itself the next time it runs. The other settings stay as they were.
- **A standard Windows account:** when the UAC prompt gets the password of another administrator, the core with TUN and the kill switch no longer exits by itself, and the connection stays.
- **Provider messages:** a subscription shows the message its provider sends, and the menu of its group opens the provider's website and support in the browser. Only http and https addresses are opened.
- **The local proxy,** with its address and links to copy, opens from the app menu and from the connection screen in both modes.
- **A program for a rule** can be picked from the running ones: a button in the value field opens the "Running programs" window with a search box. The rule gets the file name or the full path, as its kind asks.
- **Copy any preset:** presets of your own have "Make a copy" in their "…" menu, in the simple mode and in Routing. The copy repeats the saved preset, and a copy of an advanced preset stays advanced.
- **The speed chart** in Connections and Statistics has a legend with the current speeds, speed and time axes over the last minute, and a tooltip with both speeds of the chosen second on hover or with the arrow keys.
- **Hover hints** look the same across the app and stay inside the window. The full text of a cut name shows only while it is actually cut.
- **Ctrl+K search** in advanced mode opens the settings page right at the setting found.
- **A narrow window and large text:** long names end with an ellipsis and no longer push screens apart, menus and lists fit the window, rules in a narrow card take two lines, and the buttons of the preset editor wrap onto a second line.
- **Sizes and speeds** that round up to 1024 show in the next unit: "1 MB/s" instead of "1 024 KB/s".
- **OTP codes** that ran out while their tab was closed no longer show "0 s".
- **OpenVPN|BY:** profiles and endpoints for OpenVPN|BY servers with Belarusian cryptography — BTLS, belt and bash. Poros recognizes such an `.ovpn` by itself. A bign key under a password opens with the password from the profile, and a wrong password stops Start and names the server.
- **An `.ovpn` with its keys in separate files** no longer fails to import: the profile opens in the editor, and the keys and certificates are chosen with "From file…". An endpoint from such a file shows which data is missing.
- **The `cipher` line in `.ovpn`:** configs with it, which is most files, no longer fail at Start.
- **Secrets are encrypted:** passwords, keys, subscription links, OTP secrets, the password of the local proxy and the WARP keys no longer lie in Poros's data as plain text. Windows DPAPI protects them for this computer.
- **The folder on another computer** opens without its secrets. Such servers carry a key mark, and a subscription without its link has an "Enter the link" button. After a failed Start, Poros shows where to enter the data: the subscription link, the profile in the editor or a backup. OTP codes without their secret wait until it is entered.
- **Backups with a password:** when a backup holds secrets, it can be encrypted whole with a password (AES-256-GCM, with the key derived from the password by Argon2id). Poros asks for the password when restoring. A backup without a password works as before.
- **Presets** keep the order they were created in.
- **Banners** in a narrow window move their buttons under the text.

## 0.5.0

<!-- ru -->
- **OpenVPN|BY:** профили и конечные точки для серверов OpenVPN|BY с белорусской криптографией — BTLS, belt и bash. Poros сам узнаёт такой `.ovpn`. Ключ bign под паролем открывается паролем из профиля, а при неверном пароле «Старт» останавливается и называет сервер.
- **`.ovpn` с ключами в отдельных файлах** больше не отказывает при импорте: профиль открывается в редакторе, ключи и сертификаты выбираются кнопкой «Из файла…». Конечная точка из такого файла показывает, каких данных не хватает.
- **Строка `cipher` в `.ovpn`:** конфиги с ней, а это большинство файлов, больше не падают при «Старте».
- **Секреты зашифрованы:** пароли, ключи, ссылки подписок, секреты OTP, пароль локального прокси и ключи WARP больше не лежат в данных Poros открытым текстом. Их защищает DPAPI Windows для этого компьютера.
- **Папка на другом компьютере** открывается без секретов. Такие серверы помечены ключом, а у подписки без ссылки есть кнопка «Ввести ссылку». При неудачном «Старте» Poros подсказывает, куда ввести данные: ссылку подписки, профиль в редакторе или резервную копию. Коды OTP без секрета ждут, пока его введут.
- **Резервная копия с паролем:** если в копии есть секреты, её можно целиком зашифровать паролем (AES-256-GCM, ключ из пароля получается Argon2id). При восстановлении Poros спросит пароль. Копия без пароля работает как раньше.
- **Пресеты** остаются в том порядке, в котором их создали.
- **Баннеры** в узком окне переносят кнопки под текст.

<!-- en -->
- **OpenVPN|BY:** profiles and endpoints for OpenVPN|BY servers with Belarusian cryptography — BTLS, belt and bash. Poros recognizes such an `.ovpn` by itself. A bign key under a password opens with the password from the profile, and a wrong password stops Start and names the server.
- **An `.ovpn` with its keys in separate files** no longer fails to import: the profile opens in the editor, and the keys and certificates are chosen with "From file…". An endpoint from such a file shows which data is missing.
- **The `cipher` line in `.ovpn`:** configs with it, which is most files, no longer fail at Start.
- **Secrets are encrypted:** passwords, keys, subscription links, OTP secrets, the password of the local proxy and the WARP keys no longer lie in Poros's data as plain text. Windows DPAPI protects them for this computer.
- **The folder on another computer** opens without its secrets. Such servers carry a key mark, and a subscription without its link has an "Enter the link" button. After a failed Start, Poros shows where to enter the data: the subscription link, the profile in the editor or a backup. OTP codes without their secret wait until it is entered.
- **Backups with a password:** when a backup holds secrets, it can be encrypted whole with a password (AES-256-GCM, with the key derived from the password by Argon2id). Poros asks for the password when restoring. A backup without a password works as before.
- **Presets** keep the order they were created in.
- **Banners** in a narrow window move their buttons under the text.

## 0.4.0

<!-- ru -->
- **Kill switch рядом с zapret и GoodbyeDPI:** раньше вместе с ними Kill switch закрывал весь интернет. Пока загружен их драйвер WinDivert, Kill switch работает в совместимом режиме: пропускает пакеты, которые WinDivert отправляет дальше, а остальное блокирует как обычно. В это время рядом с чипом Kill switch в заголовке стоит восклицательный знак с подсказкой.
- **Папка с кириллицей в пути:** если в названии папки Poros есть заглавные буквы не латиницей, Kill switch больше не блокирует сам Poros, а Strict Route — его DNS.
- **Первая страница без ожидания:** сразу после включения компьютера первая страница больше не ждёт около 20 секунд. Сертификаты DNS Google, Cloudflare и Quad9 Poros проверяет сам: по встроенным корням и по корням, установленным в Windows.
- **IPv6 по умолчанию выключен:** сайты, которые идут напрямую, открываются в сетях без IPv6, программы сразу переходят на IPv4. Сохранённые настройки не меняются. Серверам и сетям только с IPv6 нужен включённый IPv6.
- **Программы в правилах** совпадают по имени и по пути в любом регистре: правило для `game.exe` срабатывает и для `Game.exe`.
- **Импорт пресета под занятым именем** спрашивает: «Заменить», «Создать новый» или «Отмена». После замены пресет остаётся выбранным и на своём месте.
- **Окна:** окно, открытое последним, всегда сверху и получает клики и фокус.

<!-- en -->
- **Kill switch next to zapret and GoodbyeDPI:** the kill switch used to cut the whole internet next to them. While their WinDivert driver is loaded, the kill switch works in compatible mode: it lets out the packets WinDivert sends on and blocks the rest as usual. Meanwhile an exclamation mark with a hint stands next to the kill switch chip in the title bar.
- **A folder with Cyrillic in its path:** when the name of the Poros folder has capital letters other than Latin, the kill switch no longer blocks Poros itself, nor Strict Route its DNS.
- **The first page without a wait:** right after the computer starts, the first page no longer waits about 20 seconds. Poros verifies the certificates of the Google, Cloudflare and Quad9 DNS itself, by the built-in roots and the roots installed in Windows.
- **IPv6 is off by default:** sites that go direct open in networks without IPv6, as programs move to IPv4 at once. Saved settings stay as they are. Servers and networks with IPv6 only need IPv6 turned on.
- **Programs in rules** match by name and by path in any letter case: a rule for `game.exe` also catches `Game.exe`.
- **Importing a preset under a taken name** asks: "Replace", "Create new" or "Cancel". After a replace the preset stays chosen and in its place.
- **Dialogs:** the dialog opened last is always on top and gets the clicks and the focus.

## 0.3.0

<!-- ru -->
- **Подписка по ссылке из браузера:** ссылка `poros://addsub/` теперь принимает адрес подписки как есть, а не только в base64. Название после `#` работает в обоих видах. Формат ссылки для страниц провайдеров описан в README.
- **Подписка уже добавлена:** ссылка на подписку, которая уже есть в Poros, открывает окно с её именем и временем обновления. Из него подписку можно обновить или показать её группу.

<!-- en -->
- **Subscription links from the browser:** a `poros://addsub/` link now takes the subscription URL as it is, not only in base64. A name after `#` works in both forms. The README describes the link format for provider pages.
- **Subscription already added:** a link to a subscription Poros already has opens a dialog with its name and last update. From there the subscription can be updated or its group shown.

## 0.2.0

<!-- ru -->
- **Конечные точки отдельно от пресетов:** подключения OpenVPN и OpenConnect теперь в разделе «Маршрутизация → Конечные точки» расширенного режима. У каждой свои подключение, правила и выключатель, включённые работают с любым пресетом. Конечную точку можно сохранить в файл JSON с данными для входа или без них и добавить из такого файла или из `.ovpn`. Конечные точки, выбранные в пресетах 0.1.0, не переносятся: их нужно добавить заново.
- **Пресетом можно поделиться** QR-кодом в виде картинки, ссылкой или файлом JSON. Ссылки стали в несколько раз короче, прежние тоже открываются. В окно «Импорт пресета» картинку или файл можно перетащить, выбрать или вставить через Ctrl+V.
- **Редактор списков** подсказывает префиксы правил по мере ввода, а окно «Помощь» перечисляет все префиксы с примерами. Предупреждения о нераспознанных и повторных строках больше не меняют высоту поля.
- **Соединения:** пока подключения нет, экран соединений расширенного режима показывает подсказку вместо пустого графика.
- **Тексты настроек** стали точнее, у сложных настроек появились описания при наведении на значок «i».

<!-- en -->
- **Endpoints apart from presets:** OpenVPN and OpenConnect connections now live in Routing → Endpoints in advanced mode. Each one has its own connection, rules and switch, and enabled ones work with any preset. An endpoint can be saved to a JSON file with or without the data for signing in, and added from such a file or from an `.ovpn` file. Endpoints chosen in 0.1.0 presets are not carried over: add them again.
- **Share a preset** as a picture of its QR code, a link or a JSON file. Links are several times shorter, and the old ones still open. A picture or a file can be dropped into the "Import a preset" dialog, picked, or pasted with Ctrl+V.
- **The lists editor** suggests rule prefixes as you type, and its Help dialog lists every prefix with examples. Warnings about unrecognized and repeated lines no longer change the height of the field.
- **Connections:** while not connected, the connections screen of advanced mode shows a hint instead of an empty chart.
- **Setting texts** are more precise, and complex settings have notes on hover over the "i" icon.

## 0.1.0

<!-- ru -->
Первый выпуск Poros — портативного клиента VPN и прокси для Windows на sing-box и Xray-core.

- **Простой режим:** мастер первого запуска, подписки и серверы с проверкой задержки, TUN и системный прокси по отдельности, пресеты маршрутизации со своими списками, проверка IP и утечки DNS.
- **Расширенный режим:** свои группы и профили, редактор профиля, цепочки, правила маршрутизации, конечные точки OpenVPN и OpenConnect, DNS и WARP, настройки входящих, TUN, протоколов, сети и безопасности, соединения, журнал и статистика трафика.
- **Протоколы:** VLESS с REALITY и XHTTP, VMess, Trojan, Shadowsocks и ShadowTLS, Hysteria и Hysteria2, TUIC, AnyTLS, WireGuard, Naive, SSH, Snell, SOCKS и HTTP, OpenVPN, OpenConnect, MASQUE.
- **Kill switch:** при обрыве трафик VPN не уходит мимо сервера. Режимы «При подключении» (по умолчанию) и «Всегда».
- **Инструменты:** коды OTP, QR-коды, замер скорости, поиск Ctrl+K, горячие клавиши, резервные копии.
- **Система:** трей с выбором пресета, автозапуск, ссылки `poros://`, обновления с GitHub по кнопке «Перезапустить и обновить».

Нужна 64-битная Windows 10 или 11 с WebView2 Runtime (в Windows 11 он встроен). Poros не устанавливается: распакуйте архив в любую папку, где можно писать, и запустите `Poros.exe`, данные хранятся в папке `config` рядом с ним. Файлы не подписаны, поэтому при первом запуске Windows SmartScreen может предупредить: «Подробнее» → «Выполнить в любом случае». Для TUN Poros запрашивает права администратора.

<!-- en -->
The first release of Poros, a portable VPN and proxy client for Windows on sing-box and Xray-core.

- **Simple mode:** a first-run wizard, subscriptions and servers with latency tests, TUN and the system proxy each on its own, routing presets with your own lists, an IP and DNS leak check.
- **Advanced mode:** your own groups and profiles, the profile editor, chains, routing rules, OpenVPN and OpenConnect endpoints, DNS and WARP, settings for inbounds, TUN, protocols, network and security, connections, the log and traffic statistics.
- **Protocols:** VLESS with REALITY and XHTTP, VMess, Trojan, Shadowsocks and ShadowTLS, Hysteria and Hysteria2, TUIC, AnyTLS, WireGuard, Naive, SSH, Snell, SOCKS and HTTP, OpenVPN, OpenConnect, MASQUE.
- **Kill switch:** when the connection drops, VPN traffic does not go around the server. Modes "While connected" (the default) and "Always".
- **Tools:** OTP codes, QR codes, a speed test, Ctrl+K search, hotkeys, backups.
- **System:** a tray menu with the preset choice, start with Windows, `poros://` links, updates from GitHub with the "Restart and update" button.

Needs 64-bit Windows 10 or 11 with the WebView2 Runtime, which Windows 11 has built in. Poros has no installer: unpack the archive into any folder you can write to and run `Poros.exe`; its data stays in the `config` folder next to it. The files are not signed, so Windows SmartScreen may warn on the first start: More info → Run anyway. For TUN, Poros asks for administrator rights.
