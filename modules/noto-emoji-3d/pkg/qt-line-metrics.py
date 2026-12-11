"""Copy an sbix emoji font with a 4-byte 'bdat' table added, so Qt measures
its lines right.

Qt (QFontEngine::initializeHeightMetrics) reads a font's line metrics from its
hhea and OS/2 tables, in font units over the em size. For a bitmap-only font
the em size it uses is the bitmap's pixel size, so it skips those tables when
the font has an EBLC, CBLC or bdat table. sbix (Apple's colour bitmaps, which
the Noto 3D emoji use) is not in that list: a line holding an emoji comes out
about ten times too tall. FreeType reads bdat only beside a bloc table, so
nothing but Qt's check sees the new table.

    python -I qt-line-metrics.py in.ttf out.ttf
"""
import struct
import sys


def checksum(data):
    data += b"\0" * (-len(data) % 4)
    return sum(struct.unpack(">%dI" % (len(data) // 4), data)) & 0xFFFFFFFF


src, dst = sys.argv[1], sys.argv[2]
font = open(src, "rb").read()
count = struct.unpack(">H", font[4:6])[0]
tables = [list(struct.unpack(">4sIII", font[12 + 16 * i:28 + 16 * i])) for i in range(count)]
tags = {t[0] for t in tables}
if b"sbix" not in tags or tags & {b"bdat", b"bloc", b"EBLC", b"CBLC"}:
    sys.exit(f"{src}: expected an sbix font without bdat, bloc, EBLC or CBLC tables")

# The new directory entry pushes every table 16 bytes further (still 4-aligned);
# bdat goes at the end: a header (version 2.0) and nothing else.
body = font[12 + 16 * count:]
body += b"\0" * (-len(body) % 4)
bdat = struct.pack(">I", 0x00020000)
for t in tables:
    t[2] += 16
count += 1
tables.append([b"bdat", checksum(bdat), 12 + 16 * count + len(body), len(bdat)])
tables.sort(key=lambda t: t[0])

selector = count.bit_length() - 1
out = bytearray(font[:4] + struct.pack(">HHHH", count, 16 << selector, selector, 16 * count - (16 << selector)))
for t in tables:
    out += struct.pack(">4sIII", *t)
out += body + bdat

# head.checkSumAdjustment covers the whole file.
head = next(t[2] for t in tables if t[0] == b"head")
out[head + 8:head + 12] = bytes(4)
out[head + 8:head + 12] = struct.pack(">I", (0xB1B0AFBA - checksum(bytes(out))) & 0xFFFFFFFF)
open(dst, "wb").write(out)
