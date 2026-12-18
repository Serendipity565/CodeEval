for _ in range(int(input())):
    n = int(input())
    lst = [*map(int, input().split())]
    ones = lst.count(1)
    zeros = lst.count(0)
    res = (ones * max(zeros, 1) + zeros * max(ones, 1))
    print(res)
