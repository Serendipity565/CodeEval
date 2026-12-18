kl = int(input())
for kkl in range(kl):
  n = int(input())
  a= list(map(int, input().split()))

  rz=1
  pr=3
  for i in range(n):
    if pr==2:
      continue
    if a[i]==0 and pr==0:
      pr=2
    elif a[i]==0 and pr==1:
      pr=0
    elif a[i]==1 and pr==1:
      rz+=5
    elif a[i]==1 and (pr==0 or pr==3):
      rz+=1
      pr=1
  if pr==2:
    print(-1)
  else:
    print(rz)

    