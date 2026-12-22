for _ in range(int(input())):
    n, m = map(int, input().split())
    arr = list(map(int, input().split()))
    k = 0
    sits = ['0'] * m
    arr2 = sorted(arr)
    for i in range(m):
        l = 0
        p = 0
        while p < m and arr2[p] != arr[i]:
            l += 1
            p += 1
        while p < m and arr2[p] == arr[i]:
            l += 1
            p += 1

        for j in range(l):
            if sits[j] != '0':
                k += 1
        sits[l - 1] = str(arr[i])
        arr[i] = -1
        arr2[p - 1] = -1
    print(k)
