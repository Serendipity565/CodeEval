cases = int(input())
for i in range(cases):
    n = int(input())
    arr = list(map(int, input().split()))
    count = 0
    max = arr[n-1]
    for i, item in enumerate(reversed(arr)):
        if item>max:
            max = item
            count += 1
    print(count)


# while flag:
#     last = new[len(new)-1]
#     flag = False
#     new2 = []
#     if last == max(new):
#         pass
#     for item in new:
#         if item > last:
#             flag = True
#             new2.append(item)
#     new = new2
#     count += 1
# print(count-1)