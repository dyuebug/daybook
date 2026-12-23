# 全局日历的数据与维护

## 日期与隐私

“今天”采用运行日序的电脑的系统日期。月历以周一为首列，按公历日期查询节假日和农历。月初和节气采用香港天文台所列民用日期（UTC+8），在其他时区浏览时也按同一公历日显示。干支生肖以农历正月初一换年，闰月不重复庆祝同名农历节日。除夕取正月初一前一天。

`frontend/app/navigation.js` 在进入日历时并行获取选中日记录、42 天分类摘要并加载 `frontend/pages/calendar/calendar.js`。日历仅为这 42 个日期查询本地历表。多项节日和节气重合时，月格优先显示农历节日，详情逐项展示。个人数据只用于记录列表和分类圆点。

`frontend/pages/calendar/almanac.js` 按日期从内置文字和配色中选取运势。同一版本的同一日期在各设备上一致，内容仅供娱乐，不读取出生信息、健康记录或笔记。日历无需访问外部服务，不写入数据库，不改变统计、提醒和 ICS。

## 中国大陆全体公民放假调休

| 年份 | 国务院办公厅原文 | 放假天数（含假期内周末） | 补班天数 |
| --- | --- | ---: | ---: |
| 2025 | [2025 年部分节假日安排](https://www.gov.cn/zhengce/zhengceku/202411/content_6986383.htm) | 28 | 5 |
| 2026 | [2026 年部分节假日安排](https://www.gov.cn/zhengce/zhengceku/202511/content_7047091.htm) | 33 | 6 |
| 2027 | [2027 年部分节假日安排](https://www.gov.cn/zhengce/zhengceku/202611/content_7085102.htm) | 29 | 5 |

请在官方通知发布后将完整年度数据按起始日顺序追加到 `frontend/pages/calendar/holidays.js` 的 periods，依次填入名称、起始日、结束日和全部补班日。单天假期的起止日相同。保留来源链接，同步更新 `tools/holidays.test.mjs` 的年度总数、补班日及边界测试。普通周末、传统节日和纪念日不会自行添加「休」「班」。本版未覆盖地区特别安排、单位作息和部分公民假期。

## 农历与节气

依据香港天文台[公历与农历日期对照表](https://www.hko.gov.hk/tc/gts/time/conversion.htm)，例如 [2026 年表](https://www.hko.gov.hk/tc/gts/time/calendar/pdf/files/2026.pdf)。日序自行提取日期并转换为简体中文显示。资料会随官方修订而变化，程序不自动联网更新。

当前完整覆盖 2024–2035 年。更新时在源码目录中操作，日常构建和运行不需要下列生成工具。

1. 调整 `tools/calendar_data.py` 中的 FIRST 和 LAST，额外准备前后各一年以核验跨年月份。将繁体中文 PDF 存入 `artifacts/hko`，以年份命名。
2. 使用 `pdftotext -layout artifacts/hko/2026.pdf artifacts/hko/2026.txt` 的方式逐年转换，采用 UTF-8。不同 PDF 提取工具的分行可能不同，遇到校验异常应对照原表检查。
3. 执行 `python tools/calendar_data.py`。工具核对每月列数、24 个节气名称和顺序、闰月以及相邻月初间隔，生成 `frontend/pages/calendar/calendar-data.js`。2033 年闰十一月的月份名称在原 PDF 提取结果中跨行，已有专门处理。
4. 更新边界用例，运行 `node tools/almanac.test.mjs` 和 `node tools/holidays.test.mjs`。重新构建日序后运行 `node tools/smoke.cjs` 做浏览器验证。
