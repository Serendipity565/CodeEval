def main():
    t = int(input())

    for i in range(t):

        n, m = map(int, input().split())
        arr = list(map(int, input().split()))

        print(sorted(arr))

        seats = [0 for i in range(300)]

        inc = 0
        for j in arr:
            for k in range(j % 300):
                if seats[k] != 0 and seats[k] != j % 300:
                    inc += 1
            seats[j % 300 - 1] = j % 300

        print(inc)
main()