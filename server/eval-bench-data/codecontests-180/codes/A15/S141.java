import java.util.*;
public class Main {
	public static void main(String[] args){
		Scanner sc = new Scanner(System.in);

		// long mod = 1_000_000_007L;
		// long mod = 998_244_353L;

		int t = sc.nextInt();

		for ( int zzz=0; zzz<t; zzz++ ) {

			int n = sc.nextInt();

			int cnt0 = 0;
			int cnt1 = 0;
			for ( int i=0; i<n; i++ ) {
				int a = sc.nextInt();

				if ( a==0 ) cnt0++;
				if ( a==1 ) cnt1++;
			}

			long ans = (long)cnt1;
			for ( int i=0; i<cnt0; i++ ) {
				ans *= 2L;
			}

			System.out.println(ans);
		}
	}
}
