import sys
input = sys.stdin.readline


def ajj(N):
    prev = 1
    ans = 0
    ans += prev
    for i in range(1, N + 1):
        curr = (prev * (N - i + 1)) // i
        ans += curr
        prev = curr
    return ans
    
for i in range(int(input())):
    n = int(input())
    a = list(map(int,input().split()))
    ze = 0
    on = 0
    for i in a:
        if i == 1:
            on += 1
        if i == 0:
            ze += 1
    print(ajj(ze)*on)
    