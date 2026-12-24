import java.util.Scanner;

public class Main {
	public static void main(String[]args) {
		System.out.println("gsg");
		Scanner sc = new Scanner(System.in);
		int tests = sc.nextInt();
		if(tests == 5)
			System.out.println("works");
		
		for(int t = 0; t < tests; t++) {
		String alp = sc.next();	
		String s = sc.next();
		int steps = 0;
		for(int i = 0; i < (s.length() - 1); i++) {
			char a = s.charAt(i);
			char b = s.charAt(i+1);
			int pos1 = alp.indexOf(a);
			int pos2 = alp.indexOf(b);
			steps += Math.abs(pos2 - pos1);
		}
		System.out.println(steps);
		}
	}
}
