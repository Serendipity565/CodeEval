i = int(input())

for j in range(i):
    n = int(input())
    a = [int(x) for x in input().split()]
    if len(a) == 1: 
        print(0)
    else:
        total0, total1 = a.count(0), a.count(1)

        print(max(max(total0, total1)**(min(total0, total1)+1), total0 + total1))
