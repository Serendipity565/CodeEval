import java.util.ArrayList;
import java.util.Arrays;
import java.util.Scanner;

public class Main {
    public static void main(String[] args) {
        Scanner sc = new Scanner(System.in);
        int total = Integer.parseInt(sc.nextLine());
        for (int i = 0; i < total; i++) {
            String[] size = sc.nextLine().split(" ");
            String[] pri = sc.nextLine().split(" ");
            int[] prisort = new int[pri.length];
            for (int j = 0; j<pri.length;j++){
                prisort[j] = Integer.parseInt(pri[j]);
            }
            String[] seats = new String[Integer.parseInt(size[1])];
            Arrays.fill(seats, "0");
            Arrays.sort(prisort);
            int con = 0;
            for (String test : pri){
                boolean match = false;
                for (int j = prisort.length-1; j>=0;j--){
                    if (String.valueOf(prisort[j]).equals(test)&&!match){
                        seats[j] = "1";
                        match = true;
                        for (int loc = 0; loc<j; loc++){
                            if (seats[loc].equals("1")){
                                con++;
                            }
                        }
                    }
                }
            }
            System.out.println(con);


        }

    }
}

