t = int(input())

for _ in range(t):
	n, m = map(int, input().split())
	assert n == 1
	visions = list(map(int, input().split()))
	"""
	indices = sorted([(i, visions[i]) for i in range(m)], key=lambda t: t[1] * 1000000 - t[0])
	print(indices)

	suma = 0
	for i in range(m):
		for j in range(i+1, m):
			if indices[j][0] > indices[i][0]:
				suma += 1

	print(suma)
	"""

	###

	suma2 = 0
	for i in range(m):
		for j in range(i+1, m):
			if visions[j] > visions[i]: suma2 += 1

	print(suma2)