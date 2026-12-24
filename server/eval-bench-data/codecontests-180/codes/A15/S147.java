import java.util.Scanner;

public class Main
{
    public static void main(String[] args) {
        Scanner in = new Scanner(System.in);
        int t=in.nextInt();
        while (t-->0){
            int n=in.nextInt();
            int a[]=new int[n];
            long s1=0;
            long s0=0;
            for(int i=0;i<n;i++){
                a[i]=in.nextInt();
                if(a[i]==1) s1++;
                if(a[i]<1) s0++;
            }
                System.out.println((long)(Math.pow(2,s0)*s1));

            }

        }
    }

