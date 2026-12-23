"""从香港天文台公农历年表的 pdftotext -layout 输出生成日期索引。"""
from calendar import monthrange
from datetime import date
from pathlib import Path
import re
import unicodedata

ROOT = Path(__file__).resolve().parents[1]
FIRST, LAST = 2024, 2035
MONTHS = '正 二 三 四 五 六 七 八 九 十 十一 十二'.split()
TERMS = '小寒 大寒 立春 雨水 驚蟄 春分 清明 穀雨 立夏 小滿 芒種 夏至 小暑 大暑 立秋 處暑 白露 秋分 寒露 霜降 立冬 小雪 大雪 冬至'.split()


def read_year(year):
    path = ROOT / 'artifacts' / 'hko' / f'{year}.txt'
    text = unicodedata.normalize('NFKC', path.read_text(encoding='utf-8'))
    assert str(year) in text.splitlines()[0]
    terms = re.findall(r'(\S{2}):\s*(\d+)\s*日', text)
    assert [t for t, day in terms] == TERMS, (year, terms)
    rows = [line.split(':')[0].split()[2:-1] for line in text.splitlines()
            if '農曆 ' in line or '日期 ' in line and line.lstrip().startswith('月')]
    assert len(rows) == 24, (year, len(rows))
    starts = {}
    for month in range(1, 13):
        top, bottom = rows[2*month-2:2*month]
        assert len(top) == len(bottom) == monthrange(year, month)[1], (year, month, top, bottom)
        for day, (a, b) in enumerate(zip(top, bottom), 1):
            if b != '月':
                continue
            # 2033 年表中「閏十一」的「一」被 PDF 分到单独一行。
            if year == 2033 and month == 12 and a == '閏十':
                a = '閏十一'
            n = MONTHS.index(a.lstrip('閏')) + 1
            starts[date(year, month, day)] = -n if a.startswith('閏') else n
    return starts, [int(day) for t, day in terms]


def build():
    starts = {}
    lines = ['// 香港天文台公历与农历对照表，由 tools/calendar_data.py 生成。',
             '// 每月两个节气的公历日，按小寒至冬至排列。', 'export const solarDays = {']
    for year in range(FIRST-1, LAST+2):
        months, terms = read_year(year)
        starts.update(months)
        if FIRST <= year <= LAST:
            lines.append(f'  {year}: {terms},')
    lines.extend(['}', '', '// 每个农历月初一的公历日期和农历月序，负数为闰月。', 'export const lunarStarts = ['])
    dates = list(starts)
    for a, b in zip(dates, dates[1:]):
        assert (b-a).days in (29, 30), (a, b)
        n = abs(starts[a])
        assert starts[b] in (-n, n % 12 + 1), (a, b, n, starts[b])
        if b.year >= FIRST and a.year <= LAST:
            lines.append(f"  ['{a}', {starts[a]}],")
    lines.append(']')
    (ROOT / 'frontend' / 'pages' / 'calendar' / 'calendar-data.js').write_text('\n'.join(lines)+'\n', encoding='utf-8', newline='\n')


if __name__ == '__main__':
    build()
