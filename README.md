# MOTSELL VPS catalog for MCP

[Русский](#русский)

Ask an MCP client which MOTSELL VPS fits a project's minimum CPU, RAM and disk requirements, and what the selected rental term costs. The tool reads the [public catalog](https://motsell.com/catalog.json); no API key or MOTSELL account is needed.

For example: "Find a VPS with at least 8 GB RAM and 80 GB disk for three months. Show the total and an English order link."

The [VPS with 8 GB of RAM and an 80 GB SSD](https://motsell.com/en/vps-vds?utm_source=github&utm_medium=repository&utm_campaign=vps_catalog_mcp_20261231&utm_content=readme_8gb_en&plan=vps-4c8g-80#order) fits this example. In the order form, switch from one month to **3 months** to see the total.

The server has one tool, `find_vps_plans`. Its arguments for that example are:

```json
{"locale":"en","term_months":3,"min_ram_gb":8,"min_disk_gb":80}
```

`locale` is `en` or `ru`, and `term_months` is 1, 3, 6 or 12. You can also specify `min_cpu` or one of the catalog plan codes: `vps-2c4g`, `vps-4c8g-80`, `vps-8c16g-160`. Omit the resource filters to list all matching offers for a term.

Results are sorted by total price for the selected term, in integer USD cents. Each match includes the plan specifications and a link that selects that plan. The catalog timestamp and source URL accompany the result. An empty list means no published offer meets the filters. The tool does not check physical capacity. Choose the rental term again on the order page and review the final payment amount there.

## Run locally

From a source checkout, use Go 1.26.11 or newer:

```sh
go build -o motsell-vps-catalog .
```

Add the binary to your MCP client's local stdio server configuration. Replace the example absolute path with the actual location of the compiled binary:

```json
{
  "mcpServers": {
    "motsell-vps-catalog": {
      "command": "/absolute/path/motsell-vps-catalog",
      "args": []
    }
  }
}
```

The only network request is a GET to `https://motsell.com/catalog.json`. The filters stay local; the server does not read user files, follow redirects, use environment-configured HTTP proxies, transmit telemetry or submit orders. It rejects stale or unrecognized catalog data. Purchase links include a fixed campaign label, with no user identifier.

`go test ./...` runs offline with synthetic catalog responses and the Go MCP SDK. To manually verify the public catalog schema, run `go test -tags livecatalog -run TestLivePublicCatalog -v`.

## Русский

Попросите MCP-клиент подобрать VPS MOTSELL по минимальному объёму памяти, диска и числу процессоров. Инструмент вернёт подходящие тарифы и полную стоимость за выбранный срок из [публичного каталога MOTSELL](https://motsell.com/catalog.json). Ключ API или аккаунт для этого не нужны.

Например: «Подбери сервер с 8 ГБ оперативной памяти и диском от 80 ГБ на три месяца. Покажи итоговую цену и ссылку на заказ».

Для этого примера подходит [VPS с 8 ГБ оперативной памяти и SSD на 80 ГБ](https://motsell.com/ru/vps-vds?utm_source=github&utm_medium=repository&utm_campaign=vps_catalog_mcp_20261231&utm_content=readme_8gb_ru&plan=vps-4c8g-80#order). В форме заказа смените срок с одного месяца на **3 месяца**, чтобы увидеть итоговую сумму.

Укажите `locale: "ru"`, если нужна страница заказа на русском. Значения `term_months`: 1, 3, 6 или 12. Остальные параметры необязательны; можно указать минимальные характеристики или конкретный `plan_code`.

Цены указаны в целых центах USD за весь срок, а не за один месяц. К каждому варианту приложена ссылка с выбранным тарифом. На странице заказа заново выберите срок и проверьте сумму платежа. Инструмент не проверяет наличие свободных серверов и не совершает покупки.

Соберите бинарный файл через Go 1.26.11 или новее и укажите его абсолютный путь в настройках локального MCP-сервера своего клиента. Пример конфигурации выше. Программа обращается только к публичному каталогу MOTSELL. Параметры подбора остаются локальными; пользовательские файлы и ключи ей не нужны.

## License

MIT. See [LICENSE](LICENSE) and [THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt).
