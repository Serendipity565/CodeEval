n = int(input())
dict_ = {}
for i in range(n):
    answer=0
    x = input()
    for ch in x:
        if ch in dict_:
            if dict_[ch] < 2:
                dict_[ch]+=1
                answer+=1
        else:
            dict_[ch]=1
            answer+=1
            
    print(answer//2)