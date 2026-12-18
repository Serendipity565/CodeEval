import sys
input = sys.stdin.readline
for _ in range(int(input())):
    n = int(input())
    l = list(map(int,input().split()))
    ans = 1
    flag = 0
    for i in range(n):
        if i == 0:
            if l[i] == 1:
                ans += 1

        else:
            if l[i-1] == 0 and l[i] == 0:
                ans = -1
                break

            if l[i] == 1 and l[i-1] == 1:
                ans += 5
                continue

            if l[i] == 1:
                ans += 1

    print(ans)