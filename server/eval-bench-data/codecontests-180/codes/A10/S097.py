for _ in range(int(input())):
	n = int(input())
	a = list(map(int,input().split()))
	o = a.count(1)
	z = a.count(0)
	if z>0:
		print(2*z*o)
	else:
		print(o)