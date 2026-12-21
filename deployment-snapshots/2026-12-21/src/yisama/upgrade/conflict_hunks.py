"""Validate Git diff3 output and locate conflicts without publishing source text."""

import re


def conflict_markers(sides):
    # A source file can already contain conflict markers, including in raw strings.
    width = 7
    while True:
        markers = (b"<" * width + b" local", b"|" * width + b" reference",
                   b"=" * width, b">" * width + b" target")
        if not any(marker in data for data in sides.values() for marker in markers):
            return markers
        width *= 2


def lines(data):
    # Git counts LF, not the additional control characters splitlines() accepts.
    if not data:
        return []
    return [line.removesuffix(b"\r") for line in data.removesuffix(b"\n").split(b"\n")]


def parse_hunks(output, status, markers, sides, *, locate):
    merged = lines(output)
    positions = [i for i, line in enumerate(merged) if line in markers]
    if (len(positions) % 4 or min(len(positions) // 4, 127) != status
            or any(merged[pos] != markers[i % 4] for i, pos in enumerate(positions))):
        raise ValueError("git merge-file returned inconsistent diff3 markers or conflict count")
    blocks = [positions[i:i + 4] for i in range(0, len(positions), 4)]
    if not locate or not blocks:
        return blocks

    result = [{"diff3": {"start": block[0] + 1, "lines": block[-1] - block[0] + 1}}
              for block in blocks]
    for side, (name, data) in enumerate(sides.items()):
        source = lines(data)
        declarations = go_declarations(data)
        cursor = 0
        for i, block in enumerate(blocks):
            fragment = merged[block[side] + 1:block[side + 1]]
            left = blocks[i - 1][-1] + 1 if i else 0
            right = blocks[i + 1][0] if i + 1 < len(blocks) else len(merged)
            before = merged[max(left, block[0] - 8):block[0]]
            after = merged[block[-1] + 1:min(right, block[-1] + 9)]
            start = locate_fragment(source, cursor, fragment, before, after)
            entry = {"start": None, "lines": len(fragment), "declarations": []}
            if start is not None:
                cursor = start + len(fragment)
                entry["start"] = start + 1
                entry["declarations"] = [
                    {"line": line, "name": symbol}
                    for line, end, symbol in declarations
                    if line <= max(cursor, start + 1) and end >= start + 1
                ]
            result[i][name] = entry
    return result


def locate_fragment(source, cursor, fragment, before, after):
    # Earlier non-conflicting changes may shift each side by a different amount.
    # Rank repeated blocks by adjacent unchanged lines; never break ties by offset.
    size = len(fragment)
    best = None
    score = -1
    for pos in range(cursor, len(source) - size + 1):
        if size and (source[pos] != fragment[0] or source[pos:pos + size] != fragment):
            continue
        matching = 0
        for distance, line in enumerate(reversed(before), 1):
            if pos < distance or source[pos - distance] != line:
                break
            matching += 1
        for distance, line in enumerate(after):
            if pos + size + distance >= len(source) or source[pos + size + distance] != line:
                break
            matching += 1
        if matching > score:
            best, score = pos, matching
        elif matching == score:
            best = None
    return best


# Lex only enough Go to exclude fake declarations and braces inside comments,
# strings and runes. Emit identifiers and line numbers, never signatures or values.
NON_CODE = re.compile(r'''//[^\n]*|/\*.*?(?:\*/|\Z)|`[^`]*(?:`|\Z)|"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*' ''',
                      re.S | re.X)
DECLARATION = re.compile(
    r"^\s*(func|type|var|const|package|import)\s+"
    r"(?:(?:\((?:\w+\s+)?\*?(\w+)(?:\[[^)]*\])?\)\s*)?(\w+)|(\())"
)


def go_declarations(data):
    code = NON_CODE.sub(lambda match: " " + "\n" * match[0].count("\n"),
                        data.decode("utf-8-sig"))
    spans = []
    depth = 0
    for number, line in enumerate(code.split("\n"), 1):
        if not depth:
            match = DECLARATION.match(line)
            if match:
                kind, receiver, name, group = match.groups()
                qualified = f"{receiver}.{name}" if receiver else name
                symbol = kind if group else f"{kind} {qualified}"
                spans.append([number, number, symbol])
        if depth and spans:
            spans[-1][1] = number
        depth += sum(line.count(c) for c in "{([") - sum(line.count(c) for c in "})]")
        depth = max(depth, 0)
    return spans
