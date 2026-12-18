cases = int(input())
fin = list()
for i in range(cases):
    n = input()
    check = list()
    for j in n:
        if check.count(j)<2:
            check.append(j)
        print(check)        
    fin.append(len(check)//2)
print(i)