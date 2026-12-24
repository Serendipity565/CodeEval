
import java.util.Arrays;
import java.util.Scanner;

public class Main {
	@SuppressWarnings("resource")
	public static void main(String[] args) {
		Scanner in=new Scanner(System.in);
		int t=in.nextInt();
		for(int i=1;i<=t;i++) {
			int ans=0;
			in.nextLine();
			int x=in.nextInt();
			in.nextLine();
			long[] a=new long[x];
			for(int j=0;j<x;j++) {
				a[j]=in.nextLong();
			}
			long flag=a[x-1];
			for(int j=x-2;j>=0;j--) {
				if(a[j]>flag) {
					
					ans++;
					flag=a[j];
					}
			}
			System.out.println(ans);
		}
	}
}
