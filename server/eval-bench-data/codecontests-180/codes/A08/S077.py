import math

N = int(input())
for _ in range(N):
    s = input()
    # print(s)
    zzz = math.floor(len(set(s))/2)
    red, green = set(), set()
    for c in s:
        if c not in red and len(red)<len(green):
            red.add(c)
            continue
        if c not in green:
            green.add(c)
    # print(s, red, green)
    print(min(len(red), len(green)))





