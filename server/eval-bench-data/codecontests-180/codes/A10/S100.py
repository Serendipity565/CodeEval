t = int(input())
for _ in range(t):
    n = int(input())
    a = [int(i) for i in input().split()]
    z, e = a.count(0), a.count(1)
    print(z*e)
